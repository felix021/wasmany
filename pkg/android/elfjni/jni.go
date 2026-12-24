package elfjni

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf16"

	"github.com/felix021/wasmany/pkg/android/vm"
	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

const (
	jniOK        = 0
	jniErr       = ^uint64(0)
	jniVersion16 = 0x00010006
)

func (r *Runtime) allocHandle(obj *vm.Object) uint64 {
	if obj == nil {
		return 0
	}
	r.jniMu.Lock()
	h := r.nextHandle
	r.nextHandle += 8
	r.handles[h] = obj
	r.jniMu.Unlock()
	return h
}

func (r *Runtime) getObj(h uint64) *vm.Object {
	if h == 0 {
		return nil
	}
	r.jniMu.Lock()
	o := r.handles[h]
	r.jniMu.Unlock()
	return o
}

func (r *Runtime) getClass(h uint64) *vm.Class {
	obj := r.getObj(h)
	if obj == nil {
		return nil
	}
	if c, ok := obj.Data.(*vm.Class); ok {
		return c
	}
	return obj.Class
}

func (r *Runtime) classNameToDesc(name string) string {
	if name == "" {
		return ""
	}
	if strings.HasPrefix(name, "[") || (strings.HasPrefix(name, "L") && strings.HasSuffix(name, ";")) {
		return name
	}
	return "L" + strings.ReplaceAll(name, ".", "/") + ";"
}

func (r *Runtime) setJNIExc(cpu *arm64.CPU, exc *vm.Object) {
	if exc != nil {
		msg := r.VM.GoString(exc)
		if trace, ok := exc.Data.([]string); ok && len(trace) > 0 {
			msg += " | at " + strings.Join(trace, " <- ")
		}
		r.log("[jni-exc] %s", msg)
		r.jniMu.Lock()
		r.pendingExc[cpu.ThreadID] = exc
		r.jniMu.Unlock()
	}
}

func (r *Runtime) getJNIExc(cpu *arm64.CPU) *vm.Object {
	r.jniMu.Lock()
	e := r.pendingExc[cpu.ThreadID]
	r.jniMu.Unlock()
	return e
}

func (r *Runtime) clearJNIExc(cpu *arm64.CPU) {
	r.jniMu.Lock()
	delete(r.pendingExc, cpu.ThreadID)
	r.jniMu.Unlock()
}

func (r *Runtime) regJNIFn(idx int, name string, fn TrapFunc) {
	addr := r.nextTrapAddr
	r.nextTrapAddr += 4
	r.jniFuncs[addr] = func(cpu *arm64.CPU) error {
		if r.VM != nil {
			r.VM.LockGIL()
			defer r.VM.UnlockGIL()
		}
		return fn(cpu)
	}
	r.jniFuncNames[addr] = "JNI:" + name
	r.Mem.Write64(r.jniTableAddr+uint64(idx)*8, addr)
}

func (r *Runtime) regJVMFn(idx int, name string, fn TrapFunc) {
	addr := r.nextTrapAddr
	r.nextTrapAddr += 4
	r.jniFuncs[addr] = fn
	r.jniFuncNames[addr] = "JavaVM:" + name
	r.Mem.Write64(r.jvmTableAddr+uint64(idx)*8, addr)
}

func (r *Runtime) initJNI() {
	// Allocate JNINativeInterface (234 slots) and JNIEnv*
	r.jniTableAddr = r.Mem.Calloc(234, 8)
	r.jniEnvPtr = r.Mem.Calloc(1, 8)
	r.Mem.Write64(r.jniEnvPtr, r.jniTableAddr)

	// Allocate JNIInvokeInterface (8 slots) and JavaVM*
	r.jvmTableAddr = r.Mem.Calloc(8, 8)
	r.javaVMPtr = r.Mem.Calloc(1, 8)
	r.Mem.Write64(r.javaVMPtr, r.jvmTableAddr)

	// Pre-fill all 234 JNI slots with safe descriptive stubs so no slot ever traps to PC=0x0
	for i := 0; i < 234; i++ {
		slot := i
		addr := r.nextTrapAddr
		r.nextTrapAddr += 4
		r.jniFuncNames[addr] = fmt.Sprintf("JNI:slot_%d", slot)
		r.jniFuncs[addr] = func(cpu *arm64.CPU) error {
			r.log("[jni-unimpl] slot %d (LR=0x%x)", slot, cpu.X[30])
			cpu.X[0] = 0
			return nil
		}
		r.Mem.Write64(r.jniTableAddr+uint64(slot)*8, addr)
	}

	// ---- JavaVM Invoke Interface ----
	r.regJVMFn(3, "DestroyJavaVM", func(cpu *arm64.CPU) error { cpu.X[0] = jniOK; return nil })
	attachFn := func(cpu *arm64.CPU) error {
		envOut := cpu.X[1]
		if envOut != 0 {
			r.Mem.Write64(envOut, r.jniEnvPtr)
		}
		cpu.X[0] = jniOK
		return nil
	}
	r.regJVMFn(4, "AttachCurrentThread", attachFn)
	r.regJVMFn(5, "DetachCurrentThread", func(cpu *arm64.CPU) error { cpu.X[0] = jniOK; return nil })
	r.regJVMFn(6, "GetEnv", attachFn)
	r.regJVMFn(7, "AttachCurrentThreadAsDaemon", attachFn)

	// ---- JNINativeInterface ----
	r.regJNIFn(4, "GetVersion", func(cpu *arm64.CPU) error { cpu.X[0] = jniVersion16; return nil })
	r.regJNIFn(5, "DefineClass", func(cpu *arm64.CPU) error {
		name := r.Mem.ReadCString(cpu.X[1])
		r.setJNIExc(cpu, r.VM.NewThrowable("Ljava/lang/ClassFormatError;", "DefineClass unsupported: "+name))
		cpu.X[0] = 0
		return nil
	})
	r.regJNIFn(6, "FindClass", func(cpu *arm64.CPU) error {
		name := r.Mem.ReadCString(cpu.X[1])
		desc := r.classNameToDesc(name)
		cls := r.VM.ResolveClass(desc)
		if cls == nil {
			r.setJNIExc(cpu, r.VM.NewThrowable("Ljava/lang/NoClassDefFoundError;", name))
			cpu.X[0] = 0
			return nil
		}
		cpu.X[0] = r.allocHandle(r.VM.ClassObject(cls))
		return nil
	})
	r.regJNIFn(7, "FromReflectedMethod", func(cpu *arm64.CPU) error {
		obj := r.getObj(cpu.X[1])
		if obj != nil {
			if m, ok := obj.Data.(*vm.Method); ok && m != nil && m.Class != nil {
				isStatic := (m.AccessFlags & 0x0008) != 0
				cpu.X[0] = r.lookupMethodID(m.Class, m.Name, m.Descriptor, isStatic)
				return nil
			}
		}
		cpu.X[0] = 0
		return nil
	})
	r.regJNIFn(8, "FromReflectedField", func(cpu *arm64.CPU) error {
		obj := r.getObj(cpu.X[1])
		if obj != nil {
			if f, ok := obj.Data.(*vm.Field); ok && f != nil && f.Class != nil {
				isStatic := (f.AccessFlags & 0x0008) != 0
				cpu.X[0] = r.lookupFieldID(f.Class, f.Name, f.Type, isStatic)
				return nil
			}
		}
		cpu.X[0] = 0
		return nil
	})
	r.regJNIFn(9, "ToReflectedMethod", func(cpu *arm64.CPU) error {
		r.jniMu.Lock()
		m := r.methodIDs[cpu.X[2]]
		r.jniMu.Unlock()
		if m == nil {
			cpu.X[0] = 0
			return nil
		}
		targetDesc := "Ljava/lang/reflect/Method;"
		if m.Name == "<init>" {
			targetDesc = "Ljava/lang/reflect/Constructor;"
		}
		cpu.X[0] = r.allocHandle(r.VM.NewObjectWithData(targetDesc, m))
		return nil
	})
	r.regJNIFn(12, "ToReflectedField", func(cpu *arm64.CPU) error {
		r.jniMu.Lock()
		fr := r.fieldIDs[cpu.X[2]]
		r.jniMu.Unlock()
		if fr == nil || fr.Class == nil {
			cpu.X[0] = 0
			return nil
		}
		var fld *vm.Field
		for cur := fr.Class; cur != nil; cur = cur.Super {
			if f, ok := cur.FieldDefs[fr.Name]; ok {
				fld = f
				break
			}
		}
		if fld == nil {
			fld = &vm.Field{Class: fr.Class, Name: fr.Name, Type: fr.Sig}
		}
		cpu.X[0] = r.allocHandle(r.VM.NewObjectWithData("Ljava/lang/reflect/Field;", fld))
		return nil
	})
	r.regJNIFn(10, "GetSuperclass", func(cpu *arm64.CPU) error {
		c := r.getClass(cpu.X[1])
		if c == nil || c.Super == nil {
			cpu.X[0] = 0
			return nil
		}
		cpu.X[0] = r.allocHandle(r.VM.ClassObject(c.Super))
		return nil
	})
	r.regJNIFn(11, "IsAssignableFrom", func(cpu *arm64.CPU) error {
		sub := r.getClass(cpu.X[1])
		sup := r.getClass(cpu.X[2])
		if r.VM.IsAssignableFrom(sub, sup) {
			cpu.X[0] = 1
		} else {
			cpu.X[0] = 0
		}
		return nil
	})
	r.regJNIFn(13, "Throw", func(cpu *arm64.CPU) error {
		r.setJNIExc(cpu, r.getObj(cpu.X[1]))
		cpu.X[0] = 0
		return nil
	})
	r.regJNIFn(14, "ThrowNew", func(cpu *arm64.CPU) error {
		c := r.getClass(cpu.X[1])
		msg := r.Mem.ReadCString(cpu.X[2])
		desc := "Ljava/lang/RuntimeException;"
		if c != nil {
			desc = c.Descriptor
		}
		r.setJNIExc(cpu, r.VM.NewThrowable(desc, msg))
		cpu.X[0] = 0
		return nil
	})
	r.regJNIFn(15, "ExceptionOccurred", func(cpu *arm64.CPU) error {
		cpu.X[0] = r.allocHandle(r.getJNIExc(cpu))
		return nil
	})
	r.regJNIFn(16, "ExceptionDescribe", func(cpu *arm64.CPU) error {
		if exc := r.getJNIExc(cpu); exc != nil {
			r.log("[jni-exc] %s", r.VM.GoString(exc))
		}
		return nil
	})
	r.regJNIFn(17, "ExceptionClear", func(cpu *arm64.CPU) error {
		r.clearJNIExc(cpu)
		return nil
	})
	r.regJNIFn(18, "FatalError", func(cpu *arm64.CPU) error {
		return fmt.Errorf("JNI FatalError: %s", r.Mem.ReadCString(cpu.X[1]))
	})

	// Ref management
	r.regJNIFn(19, "PushLocalFrame", func(cpu *arm64.CPU) error { cpu.X[0] = jniOK; return nil })
	r.regJNIFn(20, "PopLocalFrame", func(cpu *arm64.CPU) error {
		res := r.getObj(cpu.X[1])
		cpu.X[0] = r.allocHandle(res)
		return nil
	})
	r.regJNIFn(21, "NewGlobalRef", func(cpu *arm64.CPU) error {
		obj := r.getObj(cpu.X[1])
		if obj == nil {
			cpu.X[0] = 0
			return nil
		}
		r.jniMu.Lock()
		if existing, ok := r.objToGlobal[obj]; ok {
			r.jniMu.Unlock()
			cpu.X[0] = existing
			return nil
		}
		h := r.nextHandle
		r.nextHandle += 8
		r.handles[h] = obj
		r.objToGlobal[obj] = h
		r.jniMu.Unlock()
		cpu.X[0] = h
		return nil
	})
	r.regJNIFn(22, "DeleteGlobalRef", func(cpu *arm64.CPU) error { return nil })
	r.regJNIFn(23, "DeleteLocalRef", func(cpu *arm64.CPU) error { return nil })
	r.regJNIFn(24, "IsSameObject", func(cpu *arm64.CPU) error {
		if r.getObj(cpu.X[1]) == r.getObj(cpu.X[2]) {
			cpu.X[0] = 1
		} else {
			cpu.X[0] = 0
		}
		return nil
	})
	r.regJNIFn(25, "NewLocalRef", func(cpu *arm64.CPU) error {
		cpu.X[0] = r.allocHandle(r.getObj(cpu.X[1]))
		return nil
	})
	r.regJNIFn(26, "EnsureLocalCapacity", func(cpu *arm64.CPU) error { cpu.X[0] = jniOK; return nil })
	r.regJNIFn(226, "NewWeakGlobalRef", func(cpu *arm64.CPU) error {
		cpu.X[0] = r.allocHandle(r.getObj(cpu.X[1]))
		return nil
	})
	r.regJNIFn(227, "DeleteWeakGlobalRef", func(cpu *arm64.CPU) error { return nil })
	r.regJNIFn(228, "ExceptionCheck", func(cpu *arm64.CPU) error {
		if r.getJNIExc(cpu) != nil {
			cpu.X[0] = 1
		} else {
			cpu.X[0] = 0
		}
		return nil
	})
	r.regJNIFn(232, "GetObjectRefType", func(cpu *arm64.CPU) error {
		if cpu.X[1] == 0 {
			cpu.X[0] = 0
		} else {
			cpu.X[0] = 2 // JNIGlobalRefType
		}
		return nil
	})

	// Object creation & class inspection
	r.regJNIFn(27, "AllocObject", func(cpu *arm64.CPU) error {
		c := r.getClass(cpu.X[1])
		if c == nil {
			cpu.X[0] = 0
			return nil
		}
		cpu.X[0] = r.allocHandle(r.VM.NewObject(c.Descriptor))
		return nil
	})
	r.regJNIFn(28, "NewObject", func(cpu *arm64.CPU) error {
		return r.jniNewObject(cpu, "varargs")
	})
	r.regJNIFn(29, "NewObjectV", func(cpu *arm64.CPU) error {
		return r.jniNewObject(cpu, "valist")
	})
	r.regJNIFn(30, "NewObjectA", func(cpu *arm64.CPU) error {
		return r.jniNewObject(cpu, "array")
	})
	r.regJNIFn(31, "GetObjectClass", func(cpu *arm64.CPU) error {
		obj := r.getObj(cpu.X[1])
		if obj == nil || obj.Class == nil {
			cpu.X[0] = 0
			return nil
		}
		cpu.X[0] = r.allocHandle(r.VM.ClassObject(obj.Class))
		return nil
	})
	r.regJNIFn(32, "IsInstanceOf", func(cpu *arm64.CPU) error {
		obj := r.getObj(cpu.X[1])
		cls := r.getClass(cpu.X[2])
		if obj == nil {
			cpu.X[0] = 1
		} else if r.VM.IsAssignableFrom(obj.Class, cls) {
			cpu.X[0] = 1
		} else {
			cpu.X[0] = 0
		}
		return nil
	})

	// Method & Field IDs
	r.regJNIFn(33, "GetMethodID", func(cpu *arm64.CPU) error {
		cpu.X[0] = r.lookupMethodID(r.getClass(cpu.X[1]), r.Mem.ReadCString(cpu.X[2]), r.Mem.ReadCString(cpu.X[3]), false)
		return nil
	})
	r.regJNIFn(113, "GetStaticMethodID", func(cpu *arm64.CPU) error {
		cpu.X[0] = r.lookupMethodID(r.getClass(cpu.X[1]), r.Mem.ReadCString(cpu.X[2]), r.Mem.ReadCString(cpu.X[3]), true)
		return nil
	})
	r.regJNIFn(94, "GetFieldID", func(cpu *arm64.CPU) error {
		cpu.X[0] = r.lookupFieldID(r.getClass(cpu.X[1]), r.Mem.ReadCString(cpu.X[2]), r.Mem.ReadCString(cpu.X[3]), false)
		return nil
	})
	r.regJNIFn(144, "GetStaticFieldID", func(cpu *arm64.CPU) error {
		cpu.X[0] = r.lookupFieldID(r.getClass(cpu.X[1]), r.Mem.ReadCString(cpu.X[2]), r.Mem.ReadCString(cpu.X[3]), true)
		return nil
	})

	// Call*Method / CallNonvirtual*Method / CallStatic*Method (10 return kinds x 3 call modes)
	retKinds := []string{"L", "Z", "B", "C", "S", "I", "J", "F", "D", "V"}
	modes := []string{"varargs", "valist", "array"}
	for ki, rk := range retKinds {
		kind := rk
		for mi, md := range modes {
			mode := md
			// Virtual: 34..63
			r.regJNIFn(34+ki*3+mi, "Call"+kind+"Method_"+mode, func(cpu *arm64.CPU) error {
				return r.jniCallMethod(cpu, "virtual", kind, mode)
			})
			// Nonvirtual: 64..93
			r.regJNIFn(64+ki*3+mi, "CallNonvirtual"+kind+"Method_"+mode, func(cpu *arm64.CPU) error {
				return r.jniCallMethod(cpu, "nonvirtual", kind, mode)
			})
			// Static: 114..143
			r.regJNIFn(114+ki*3+mi, "CallStatic"+kind+"Method_"+mode, func(cpu *arm64.CPU) error {
				return r.jniCallMethod(cpu, "static", kind, mode)
			})
		}
	}

	// Instance & Static Fields (9 kinds: L, Z, B, C, S, I, J, F, D)
	fieldKinds := []string{"L", "Z", "B", "C", "S", "I", "J", "F", "D"}
	for ki, fk := range fieldKinds {
		kind := fk
		r.regJNIFn(95+ki, "Get"+kind+"Field", func(cpu *arm64.CPU) error {
			obj := r.getObj(cpu.X[1])
			fr := r.fieldIDs[cpu.X[2]]
			if obj == nil || fr == nil {
				cpu.X[0] = 0
				return nil
			}
			key := fr.Name
			if fr.Class != nil {
				key = r.VM.ResolveInstanceFieldKey(fr.Class.Descriptor, fr.Name)
			}
			r.writeJNIRet(cpu, kind, obj.GetField(key))
			return nil
		})
		r.regJNIFn(104+ki, "Set"+kind+"Field", func(cpu *arm64.CPU) error {
			obj := r.getObj(cpu.X[1])
			fr := r.fieldIDs[cpu.X[2]]
			if obj != nil && fr != nil {
				key := fr.Name
				if fr.Class != nil {
					key = r.VM.ResolveInstanceFieldKey(fr.Class.Descriptor, fr.Name)
				}
				obj.SetField(key, r.readJNIArgReg(cpu, kind, 3, 0))
				if kind == "L" && (fr.Name == "mCookie" || fr.Name == "dexElements") {
					r.syncArtDexFiles()
				}
			}
			return nil
		})
		r.regJNIFn(145+ki, "GetStatic"+kind+"Field", func(cpu *arm64.CPU) error {
			cls := r.getClass(cpu.X[1])
			fr := r.fieldIDs[cpu.X[2]]
			if cls == nil || fr == nil {
				cpu.X[0] = 0
				return nil
			}
			_ = r.VM.EnsureInit(cls)
			r.writeJNIRet(cpu, kind, r.VM.GetStaticField(cls.Descriptor, fr.Name))
			return nil
		})
		r.regJNIFn(154+ki, "SetStatic"+kind+"Field", func(cpu *arm64.CPU) error {
			cls := r.getClass(cpu.X[1])
			fr := r.fieldIDs[cpu.X[2]]
			if cls != nil && fr != nil {
				r.VM.SetStaticField(cls.Descriptor, fr.Name, r.readJNIArgReg(cpu, kind, 3, 0))
			}
			return nil
		})
	}

	// Strings (UTF-16 & Modified UTF-8)
	r.regJNIFn(163, "NewString", func(cpu *arm64.CPU) error {
		ptr, length := cpu.X[1], int(int32(cpu.X[2]))
		u := make([]uint16, length)
		for i := 0; i < length; i++ {
			v := r.Mem.Read16(ptr + uint64(i)*2)
			u[i] = v
		}
		cpu.X[0] = r.allocHandle(r.VM.NewString(string(utf16.Decode(u))))
		return nil
	})
	r.regJNIFn(164, "GetStringLength", func(cpu *arm64.CPU) error {
		s := r.VM.GoString(r.getObj(cpu.X[1]))
		cpu.X[0] = uint64(len(utf16.Encode([]rune(s))))
		return nil
	})
	getStrChars := func(cpu *arm64.CPU) error {
		s := r.VM.GoString(r.getObj(cpu.X[1]))
		isCopy := cpu.X[2]
		u := utf16.Encode([]rune(s))
		buf := r.Mem.Calloc(uint64(len(u)+1), 2)
		for i, c := range u {
			r.Mem.Write16(buf+uint64(i)*2, c)
		}
		if isCopy != 0 {
			r.Mem.Write8(isCopy, 1)
		}
		cpu.X[0] = buf
		return nil
	}
	r.regJNIFn(165, "GetStringChars", getStrChars)
	r.regJNIFn(166, "ReleaseStringChars", func(cpu *arm64.CPU) error { r.Mem.Free(cpu.X[2]); return nil })
	r.regJNIFn(224, "GetStringCritical", getStrChars)
	r.regJNIFn(225, "ReleaseStringCritical", func(cpu *arm64.CPU) error { r.Mem.Free(cpu.X[2]); return nil })
	r.regJNIFn(167, "NewStringUTF", func(cpu *arm64.CPU) error {
		if cpu.X[1] == 0 {
			cpu.X[0] = 0
			return nil
		}
		s := r.Mem.ReadCString(cpu.X[1])
		cpu.X[0] = r.allocHandle(r.VM.NewString(s))
		return nil
	})
	r.regJNIFn(168, "GetStringUTFLength", func(cpu *arm64.CPU) error {
		s := r.VM.GoString(r.getObj(cpu.X[1]))
		cpu.X[0] = uint64(len(s))
		return nil
	})
	r.regJNIFn(169, "GetStringUTFChars", func(cpu *arm64.CPU) error {
		obj := r.getObj(cpu.X[1])
		if obj == nil {
			cpu.X[0] = 0
			return nil
		}
		s := r.VM.GoString(obj)
		buf := r.Mem.DupCString(s)
		if cpu.X[2] != 0 {
			r.Mem.Write8(cpu.X[2], 1)
		}
		cpu.X[0] = buf
		return nil
	})
	r.regJNIFn(170, "ReleaseStringUTFChars", func(cpu *arm64.CPU) error { r.Mem.Free(cpu.X[2]); return nil })
	r.regJNIFn(220, "GetStringRegion", func(cpu *arm64.CPU) error {
		s := r.VM.GoString(r.getObj(cpu.X[1]))
		u := utf16.Encode([]rune(s))
		st, ln, dst := int(int32(cpu.X[2])), int(int32(cpu.X[3])), cpu.X[4]
		for i := 0; i < ln && st+i < len(u); i++ {
			r.Mem.Write16(dst+uint64(i)*2, u[st+i])
		}
		return nil
	})
	r.regJNIFn(221, "GetStringUTFRegion", func(cpu *arm64.CPU) error {
		s := r.VM.GoString(r.getObj(cpu.X[1]))
		st, ln, dst := int(int32(cpu.X[2])), int(int32(cpu.X[3])), cpu.X[4]
		if st < 0 {
			st = 0
		}
		if st+ln > len(s) {
			ln = len(s) - st
		}
		if ln > 0 {
			_ = r.Mem.WriteBytes(dst, append([]byte(s[st:st+ln]), 0))
		} else {
			r.Mem.Write8(dst, 0)
		}
		return nil
	})

	// Arrays
	r.regJNIFn(171, "GetArrayLength", func(cpu *arm64.CPU) error {
		arr := r.getObj(cpu.X[1])
		if arr == nil {
			cpu.X[0] = 0
			return nil
		}
		cpu.X[0] = uint64(arr.Len())
		return nil
	})
	r.regJNIFn(172, "NewObjectArray", func(cpu *arm64.CPU) error {
		ln := int(int32(cpu.X[1]))
		ec := r.getClass(cpu.X[2])
		initObj := r.getObj(cpu.X[3])
		desc := "[Ljava/lang/Object;"
		if ec != nil {
			desc = "[" + ec.Descriptor
		}
		arr := r.VM.NewArray(desc, ln)
		if initObj != nil {
			for i := 0; i < ln; i++ {
				arr.Refs()[i] = initObj
			}
		}
		cpu.X[0] = r.allocHandle(arr)
		return nil
	})
	r.regJNIFn(173, "GetObjectArrayElement", func(cpu *arm64.CPU) error {
		arr := r.getObj(cpu.X[1])
		idx := int(int32(cpu.X[2]))
		if arr == nil || idx < 0 || idx >= arr.Len() {
			cpu.X[0] = 0
			return nil
		}
		cpu.X[0] = r.allocHandle(arr.Refs()[idx])
		return nil
	})
	r.regJNIFn(174, "SetObjectArrayElement", func(cpu *arm64.CPU) error {
		arr := r.getObj(cpu.X[1])
		idx := int(int32(cpu.X[2]))
		val := r.getObj(cpu.X[3])
		if arr != nil && idx >= 0 && idx < arr.Len() {
			arr.Refs()[idx] = val
		}
		return nil
	})

	// Primitive arrays: Z(175), B(176), C(177), S(178), I(179), J(180), F(181), D(182)
	primArrs := []struct {
		desc string
		sz   int
	}{
		{"[Z", 1}, {"[B", 1}, {"[C", 2}, {"[S", 2}, {"[I", 4}, {"[J", 8}, {"[F", 4}, {"[D", 8},
	}
	for i, pa := range primArrs {
		desc, esz := pa.desc, pa.sz
		r.regJNIFn(175+i, "New"+desc[1:]+"Array", func(cpu *arm64.CPU) error {
			cpu.X[0] = r.allocHandle(r.VM.NewArray(desc, int(int32(cpu.X[1]))))
			return nil
		})
		r.regJNIFn(183+i, "Get"+desc[1:]+"ArrayElements", func(cpu *arm64.CPU) error {
			arr := r.getObj(cpu.X[1])
			if arr == nil {
				cpu.X[0] = 0
				return nil
			}
			buf := r.Mem.Calloc(uint64(arr.Len()+1), uint64(esz))
			r.copyArrayToMem(arr, desc, 0, arr.Len(), buf)
			if cpu.X[2] != 0 {
				r.Mem.Write8(cpu.X[2], 1)
			}
			cpu.X[0] = buf
			return nil
		})
		r.regJNIFn(191+i, "Release"+desc[1:]+"ArrayElements", func(cpu *arm64.CPU) error {
			arr := r.getObj(cpu.X[1])
			buf, mode := cpu.X[2], int32(cpu.X[3])
			if arr != nil && buf != 0 && mode != 2 { // != JNI_ABORT
				r.copyMemToArray(arr, desc, 0, arr.Len(), buf)
			}
			if mode != 1 { // != JNI_COMMIT
				r.Mem.Free(buf)
			}
			return nil
		})
		r.regJNIFn(199+i, "Get"+desc[1:]+"ArrayRegion", func(cpu *arm64.CPU) error {
			arr := r.getObj(cpu.X[1])
			if arr != nil {
				r.copyArrayToMem(arr, desc, int(int32(cpu.X[2])), int(int32(cpu.X[3])), cpu.X[4])
			}
			return nil
		})
		r.regJNIFn(207+i, "Set"+desc[1:]+"ArrayRegion", func(cpu *arm64.CPU) error {
			arr := r.getObj(cpu.X[1])
			if arr != nil {
				r.copyMemToArray(arr, desc, int(int32(cpu.X[2])), int(int32(cpu.X[3])), cpu.X[4])
			}
			return nil
		})
	}
	r.regJNIFn(222, "GetPrimitiveArrayCritical", func(cpu *arm64.CPU) error {
		arr := r.getObj(cpu.X[1])
		if arr == nil {
			cpu.X[0] = 0
			return nil
		}
		desc := arr.Class.Descriptor
		esz := 1
		switch desc {
		case "[C", "[S":
			esz = 2
		case "[I", "[F":
			esz = 4
		case "[J", "[D":
			esz = 8
		}
		buf := r.Mem.Calloc(uint64(arr.Len()+1), uint64(esz))
		r.copyArrayToMem(arr, desc, 0, arr.Len(), buf)
		if cpu.X[2] != 0 {
			r.Mem.Write8(cpu.X[2], 1)
		}
		cpu.X[0] = buf
		return nil
	})
	r.regJNIFn(223, "ReleasePrimitiveArrayCritical", func(cpu *arm64.CPU) error {
		arr := r.getObj(cpu.X[1])
		buf, mode := cpu.X[2], int32(cpu.X[3])
		if arr != nil && buf != 0 && mode != 2 {
			r.copyMemToArray(arr, arr.Class.Descriptor, 0, arr.Len(), buf)
		}
		if mode != 1 {
			r.Mem.Free(buf)
		}
		return nil
	})

	// RegisterNatives, Monitors, GetJavaVM, DirectByteBuffer
	r.regJNIFn(215, "RegisterNatives", func(cpu *arm64.CPU) error {
		cls := r.getClass(cpu.X[1])
		methodsPtr := cpu.X[2]
		nMethods := int(int32(cpu.X[3]))
		if cls != nil {
			for i := 0; i < nMethods; i++ {
				base := methodsPtr + uint64(i)*24
				namePtr := r.Mem.Read64(base)
				sigPtr := r.Mem.Read64(base + 8)
				fnPtr := r.Mem.Read64(base + 16)
				mName := r.Mem.ReadCString(namePtr)
				mSig := r.Mem.ReadCString(sigPtr)
				key := cls.Descriptor + "." + mName + mSig
				r.mu.Lock()
				r.registeredNat[key] = fnPtr
				r.mu.Unlock()
				r.log("[jni] RegisterNatives %s -> 0x%x", key, fnPtr)
			}
		}
		cpu.X[0] = jniOK
		return nil
	})
	r.regJNIFn(216, "UnregisterNatives", func(cpu *arm64.CPU) error { cpu.X[0] = jniOK; return nil })
	r.regJNIFn(217, "MonitorEnter", func(cpu *arm64.CPU) error { cpu.X[0] = jniOK; return nil })
	r.regJNIFn(218, "MonitorExit", func(cpu *arm64.CPU) error { cpu.X[0] = jniOK; return nil })
	r.regJNIFn(219, "GetJavaVM", func(cpu *arm64.CPU) error {
		if cpu.X[1] != 0 {
			r.Mem.Write64(cpu.X[1], r.javaVMPtr)
		}
		cpu.X[0] = jniOK
		return nil
	})
	r.regJNIFn(229, "NewDirectByteBuffer", func(cpu *arm64.CPU) error {
		addr, capBytes := cpu.X[1], cpu.X[2]
		bb := r.VM.NewObject("Ljava/nio/DirectByteBuffer;")
		bb.SetField("_addr", vm.LongVal(int64(addr)))
		bb.SetField("_cap", vm.LongVal(int64(capBytes)))
		if sl, ok := r.Mem.Slice(addr, capBytes); ok {
			bb.Data = sl
		}
		cpu.X[0] = r.allocHandle(bb)
		return nil
	})
	r.regJNIFn(230, "GetDirectBufferAddress", func(cpu *arm64.CPU) error {
		bb := r.getObj(cpu.X[1])
		if bb == nil {
			cpu.X[0] = 0
			return nil
		}
		cpu.X[0] = uint64(bb.GetField("_addr").Long())
		return nil
	})
	r.regJNIFn(231, "GetDirectBufferCapacity", func(cpu *arm64.CPU) error {
		bb := r.getObj(cpu.X[1])
		if bb == nil {
			cpu.X[0] = ^uint64(0)
			return nil
		}
		cpu.X[0] = uint64(bb.GetField("_cap").Long())
		return nil
	})
}

func (r *Runtime) lookupMethodID(cls *vm.Class, name, sig string, static bool) uint64 {
	if cls == nil {
		return 0
	}
	key := cls.Descriptor + "." + name + sig
	r.jniMu.Lock()
	if id, ok := r.methodKeyToID[key]; ok {
		r.jniMu.Unlock()
		return id
	}
	r.jniMu.Unlock()
	var m *vm.Method
	if static || name == "<init>" {
		m = r.VM.LookupDirectOrStatic(cls.Descriptor, name, sig)
	} else {
		m = r.VM.LookupVirtual(cls, name, sig)
	}
	params, ret := vm.ParseMethodParams(sig)
	if m == nil {
		m = &vm.Method{
			Class:      cls,
			Name:       name,
			Descriptor: sig,
			Params:     params,
			ReturnType: ret,
		}
	} else if m.Descriptor == "" && sig != "" {
		m = &vm.Method{
			ID:          m.ID,
			Class:       m.Class,
			Name:        m.Name,
			Descriptor:  sig,
			Params:      params,
			ReturnType:  ret,
			AccessFlags: m.AccessFlags,
			Code:        m.Code,
			Dex:         m.Dex,
			Native:      m.Native,
			Annotations: m.Annotations,
		}
	}
	r.jniMu.Lock()
	id := r.nextMid
	r.nextMid += 8
	r.methodIDs[id] = m
	r.methodKeyToID[key] = id
	r.jniMu.Unlock()
	return id
}

func (r *Runtime) lookupFieldID(cls *vm.Class, name, sig string, static bool) uint64 {
	if cls == nil {
		return 0
	}
	key := cls.Descriptor + "." + name + ":" + sig
	r.jniMu.Lock()
	if id, ok := r.fieldKeyToID[key]; ok {
		r.jniMu.Unlock()
		return id
	}
	id := r.nextFid
	r.nextFid += 8
	r.fieldIDs[id] = &jniFieldRef{Class: cls, Name: name, Sig: sig, Static: static}
	r.fieldKeyToID[key] = id
	r.jniMu.Unlock()
	return id
}

func (r *Runtime) unpackJNIArgs(cpu *arm64.CPU, params []string, mode string, firstReg int, valPtr uint64) []vm.Val {
	out := make([]vm.Val, len(params))
	switch mode {
	case "array":
		for i, p := range params {
			raw := r.Mem.Read64(valPtr + uint64(i)*8)
			out[i] = r.rawToVMVal(p, raw)
		}
	case "varargs":
		ir := firstReg
		vr := 0
		stackOff := uint64(0)
		for i, p := range params {
			if p == "F" || p == "D" {
				var bits uint64
				if vr < 8 {
					bits = cpu.V[vr][0]
					vr++
				} else {
					bits = r.Mem.Read64(cpu.SP + stackOff)
					stackOff += 8
				}
				if p == "F" {
					// In C varargs, float is promoted to double!
					out[i] = vm.FloatVal(float32(math.Float64frombits(bits)))
				} else {
					out[i] = vm.DoubleVal(math.Float64frombits(bits))
				}
			} else {
				var raw uint64
				if ir < 8 {
					raw = cpu.X[ir]
					ir++
				} else {
					raw = r.Mem.Read64(cpu.SP + stackOff)
					stackOff += 8
				}
				out[i] = r.rawToVMVal(p, raw)
			}
		}
	case "valist":
		// AArch64 va_list: { void *__stack; void *__gr_top; void *__vr_top; int __gr_offs; int __vr_offs; }
		stackPtr := r.Mem.Read64(valPtr)
		grTop := r.Mem.Read64(valPtr + 8)
		vrTop := r.Mem.Read64(valPtr + 16)
		grOffsU := r.Mem.Read32(valPtr + 24)
		vrOffsU := r.Mem.Read32(valPtr + 28)
		grOffs := int32(grOffsU)
		vrOffs := int32(vrOffsU)
		for i, p := range params {
			if p == "F" || p == "D" {
				var bits uint64
				if vrOffs < 0 {
					bits = r.Mem.Read64(uint64(int64(vrTop) + int64(vrOffs)))
					vrOffs += 16
				} else {
					bits = r.Mem.Read64(stackPtr)
					stackPtr += 8
				}
				if p == "F" {
					out[i] = vm.FloatVal(float32(math.Float64frombits(bits)))
				} else {
					out[i] = vm.DoubleVal(math.Float64frombits(bits))
				}
			} else {
				var raw uint64
				if grOffs < 0 {
					raw = r.Mem.Read64(uint64(int64(grTop) + int64(grOffs)))
					grOffs += 8
				} else {
					raw = r.Mem.Read64(stackPtr)
					stackPtr += 8
				}
				out[i] = r.rawToVMVal(p, raw)
			}
		}
	}
	return out
}

func (r *Runtime) rawToVMVal(typ string, raw uint64) vm.Val {
	switch typ {
	case "Z":
		return vm.BoolVal((raw & 0xff) != 0)
	case "B":
		return vm.IntVal(int32(int8(raw)))
	case "C":
		return vm.IntVal(int32(uint16(raw)))
	case "S":
		return vm.IntVal(int32(int16(raw)))
	case "I":
		return vm.IntVal(int32(raw))
	case "J":
		return vm.LongVal(int64(raw))
	case "F":
		return vm.FloatVal(math.Float32frombits(uint32(raw)))
	case "D":
		return vm.DoubleVal(math.Float64frombits(raw))
	default:
		return vm.RefVal(r.getObj(raw))
	}
}

func (r *Runtime) readJNIArgReg(cpu *arm64.CPU, kind string, intReg int, fpReg int) vm.Val {
	switch kind {
	case "F":
		return vm.FloatVal(cpu.GetS(uint32(fpReg)))
	case "D":
		return vm.DoubleVal(cpu.GetD(uint32(fpReg)))
	default:
		return r.rawToVMVal(kind, cpu.X[intReg])
	}
}

func (r *Runtime) writeJNIRet(cpu *arm64.CPU, kind string, v vm.Val) {
	switch kind {
	case "V":
	case "Z":
		if v.Bool() {
			cpu.X[0] = 1
		} else {
			cpu.X[0] = 0
		}
	case "B":
		cpu.X[0] = uint64(int64(int8(v.Int())))
	case "C":
		cpu.X[0] = uint64(uint16(v.Int()))
	case "S":
		cpu.X[0] = uint64(int64(int16(v.Int())))
	case "I":
		cpu.X[0] = uint64(int64(v.Int()))
	case "J":
		cpu.X[0] = uint64(v.Long())
	case "F":
		cpu.SetS(0, v.Float())
	case "D":
		cpu.SetD(0, v.Double())
	default:
		cpu.X[0] = r.allocHandle(v.Ref)
	}
}

func (r *Runtime) jniNewObject(cpu *arm64.CPU, mode string) error {
	cls := r.getClass(cpu.X[1])
	m := r.methodIDs[cpu.X[2]]
	if cls == nil || m == nil {
		cpu.X[0] = 0
		return nil
	}
	args := r.unpackJNIArgs(cpu, m.Params, mode, 3, cpu.X[3])
	obj := r.VM.NewObject(cls.Descriptor)
	if _, exc := r.VM.ExecMethod(m, obj, args); exc != nil {
		r.setJNIExc(cpu, exc)
		cpu.X[0] = 0
		return nil
	}
	cpu.X[0] = r.allocHandle(obj)
	return nil
}

func (r *Runtime) jniCallMethod(cpu *arm64.CPU, callType, retKind, mode string) error {
	var target *vm.Object
	var cls *vm.Class
	var m *vm.Method
	var firstReg int
	var valPtr uint64

	switch callType {
	case "virtual":
		target = r.getObj(cpu.X[1])
		r.jniMu.Lock()
		m = r.methodIDs[cpu.X[2]]
		r.jniMu.Unlock()
		firstReg = 3
		valPtr = cpu.X[3]
	case "nonvirtual":
		target = r.getObj(cpu.X[1])
		cls = r.getClass(cpu.X[2])
		r.jniMu.Lock()
		m = r.methodIDs[cpu.X[3]]
		r.jniMu.Unlock()
		firstReg = 4
		valPtr = cpu.X[4]
	case "static":
		cls = r.getClass(cpu.X[1])
		r.jniMu.Lock()
		m = r.methodIDs[cpu.X[2]]
		r.jniMu.Unlock()
		firstReg = 3
		valPtr = cpu.X[3]
	}
	if m == nil {
		cpu.X[0] = 0
		return nil
	}
	args := r.unpackJNIArgs(cpu, m.Params, mode, firstReg, valPtr)
	execM := m
	if callType == "virtual" && target != nil {
		if vmM := r.VM.LookupVirtual(target.Class, m.Name, m.Descriptor); vmM != nil {
			execM = vmM
		}
	} else if callType == "static" && cls != nil {
		if exc := r.VM.EnsureInit(cls); exc != nil {
			r.setJNIExc(cpu, exc)
			cpu.X[0] = 0
			return nil
		}
	}
	if execM.Native == nil && execM.Code == nil {
		r.log("[jni-call-unimpl] %s.%s%s", execM.Class.Descriptor, execM.Name, execM.Descriptor)
	}
	res, exc := r.VM.ExecMethod(execM, target, args)
	if exc != nil {
		r.setJNIExc(cpu, exc)
		cpu.X[0] = 0
		return nil
	}
	r.writeJNIRet(cpu, retKind, res)
	return nil
}

func (r *Runtime) copyArrayToMem(arr *vm.Object, desc string, start, length int, dst uint64) {
	if start < 0 {
		start = 0
	}
	if start+length > arr.Len() {
		length = arr.Len() - start
	}
	if length <= 0 {
		return
	}
	switch desc {
	case "[B":
		_ = r.Mem.WriteBytes(dst, arr.Bytes()[start:start+length])
	case "[Z":
		for i := 0; i < length; i++ {
			b := byte(0)
			if arr.Ints()[start+i] != 0 {
				b = 1
			}
			r.Mem.Write8(dst+uint64(i), b)
		}
	case "[C", "[S":
		for i := 0; i < length; i++ {
			r.Mem.Write16(dst+uint64(i)*2, uint16(arr.Ints()[start+i]))
		}
	case "[I", "[F":
		for i := 0; i < length; i++ {
			r.Mem.Write32(dst+uint64(i)*4, uint32(arr.Ints()[start+i]))
		}
	case "[J", "[D":
		for i := 0; i < length; i++ {
			r.Mem.Write64(dst+uint64(i)*8, uint64(arr.Ints()[start+i]))
		}
	}
}

func (r *Runtime) copyMemToArray(arr *vm.Object, desc string, start, length int, src uint64) {
	if start < 0 {
		start = 0
	}
	if start+length > arr.Len() {
		length = arr.Len() - start
	}
	if length <= 0 {
		return
	}
	switch desc {
	case "[B":
		if sl, ok := r.Mem.Slice(src, uint64(length)); ok {
			copy(arr.Bytes()[start:start+length], sl)
		}
	case "[Z":
		for i := 0; i < length; i++ {
			b := r.Mem.Read8(src + uint64(i))
			if b != 0 {
				arr.Ints()[start+i] = 1
			} else {
				arr.Ints()[start+i] = 0
			}
		}
	case "[C":
		for i := 0; i < length; i++ {
			v := r.Mem.Read16(src + uint64(i)*2)
			arr.Ints()[start+i] = int64(v)
		}
	case "[S":
		for i := 0; i < length; i++ {
			v := r.Mem.Read16(src + uint64(i)*2)
			arr.Ints()[start+i] = int64(int16(v))
		}
	case "[I", "[F":
		for i := 0; i < length; i++ {
			v := r.Mem.Read32(src + uint64(i)*4)
			arr.Ints()[start+i] = int64(int32(v))
		}
	case "[J", "[D":
		for i := 0; i < length; i++ {
			v := r.Mem.Read64(src + uint64(i)*8)
			arr.Ints()[start+i] = int64(v)
		}
	}
}

// jniMangle encodes a JNI identifier component per JNI Specification §11.3.
func jniMangle(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '_':
			b.WriteString("_1")
		case ';':
			b.WriteString("_2")
		case '[':
			b.WriteString("_3")
		case '/', '.':
			b.WriteByte('_')
		default:
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
				b.WriteRune(r)
			} else {
				fmt.Fprintf(&b, "_0%04x", uint16(r))
			}
		}
	}
	return b.String()
}

func (r *Runtime) resolveNativeSym(m *vm.Method) (uint64, string) {
	key := m.Class.Descriptor + "." + m.Name + m.Descriptor
	r.mu.Lock()
	va, ok := r.registeredNat[key]
	r.mu.Unlock()
	if ok {
		return va, key
	}
	shortSym := shortJNISymbol(m)
	r.mu.Lock()
	va, ok = r.ExportSyms[shortSym]
	r.mu.Unlock()
	if ok {
		return va, shortSym
	}
	// Overloaded JNI symbol
	if idx := strings.IndexByte(m.Descriptor, ')'); idx > 1 {
		paramSig := m.Descriptor[1:idx]
		longSym := shortSym + "__" + jniMangle(paramSig)
		r.mu.Lock()
		va, ok = r.ExportSyms[longSym]
		r.mu.Unlock()
		if ok {
			return va, longSym
		}
	}
	return 0, shortSym
}

func shortJNISymbol(m *vm.Method) string {
	clsName := strings.TrimPrefix(strings.TrimSuffix(m.Class.Descriptor, ";"), "L")
	return "Java_" + jniMangle(clsName) + "_" + jniMangle(m.Name)
}

// InvokeJNI is plugged into vm.VM.NativeFallback to run ARM64 JNI methods transparently!
func (r *Runtime) InvokeJNI(m *vm.Method, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
	var va uint64
	var symName string
	if r.Initialized() && !r.isClosed() {
		va, symName = r.resolveNativeSym(m)
	} else {
		symName = shortJNISymbol(m)
	}
	if va == 0 {
		if !m.IsStatic() && self != nil && m.Class != nil && m.Class.Super != nil {
			if supM := r.VM.LookupVirtual(m.Class.Super, m.Name, m.Descriptor); supM != nil && supM != m && (supM.Code != nil || supM.Native != nil) {
				guardKey := fmt.Sprintf("%d:%s.%s%s:%p", curGoID(), m.Class.Descriptor, m.Name, m.Descriptor, self)
				r.superJniMu.Lock()
				if r.superJniActive == nil {
					r.superJniActive = make(map[string]bool)
				}
				already := r.superJniActive[guardKey]
				if !already {
					r.superJniActive[guardKey] = true
				}
				r.superJniMu.Unlock()
				if !already {
					defer func() {
						r.superJniMu.Lock()
						delete(r.superJniActive, guardKey)
						r.superJniMu.Unlock()
					}()
					return r.VM.ExecMethod(supM, self, args)
				}
			}
		}
		r.log("[jni-missing] %s.%s%s (sym=%s)", m.Class.Descriptor, m.Name, m.Descriptor, symName)
		return r.VM.DefaultMissingMethodRet(m), nil
	}
	r.log("[jni-invoke] %s (0x%x)", symName, va)

	// Build AAPCS64 integer + FP argument arrays
	intArgs := []uint64{r.jniEnvPtr}
	if m.IsStatic() {
		intArgs = append(intArgs, r.allocHandle(r.VM.ClassObject(m.Class)))
	} else {
		intArgs = append(intArgs, r.allocHandle(self))
	}
	var fpArgs []uint64
	for i, p := range m.Params {
		var av vm.Val
		if i < len(args) {
			av = args[i]
		}
		switch p {
		case "F":
			fpArgs = append(fpArgs, uint64(math.Float32bits(av.Float())))
		case "D":
			fpArgs = append(fpArgs, math.Float64bits(av.Double()))
		case "Z":
			if av.Bool() {
				intArgs = append(intArgs, 1)
			} else {
				intArgs = append(intArgs, 0)
			}
		case "B":
			intArgs = append(intArgs, uint64(int64(int8(av.Int()))))
		case "C":
			intArgs = append(intArgs, uint64(uint16(av.Int())))
		case "S":
			intArgs = append(intArgs, uint64(int64(int16(av.Int()))))
		case "I":
			intArgs = append(intArgs, uint64(int64(av.Int())))
		case "J":
			intArgs = append(intArgs, uint64(av.Long()))
		default:
			intArgs = append(intArgs, r.allocHandle(av.Ref))
		}
	}

	var cpu *arm64.CPU
	if cur := r.currentNativeCPU(); cur != nil {
		// Nested JNI callback invoked from a native trap handler: keep the same
		// ARM64 CPU/thread identity (ThreadID, TLS, stack) as the calling thread.
		cpu = cur
	} else if curGoID() == r.mainGID && r.mainCPUMu.TryLock() {
		cpu = r.CPU
		defer r.mainCPUMu.Unlock()
	} else {
		cpu = r.acquireJNICPU()
		defer r.releaseJNICPU(cpu)
	}
	r.clearJNIExc(cpu)
	var (
		retInt uint64
		retFP  uint64
		err    error
	)
	if r.VM != nil {
		r.VM.YieldGIL(func() {
			retInt, retFP, err = r.callARM64On(cpu, va, intArgs, fpArgs)
		})
	} else {
		retInt, retFP, err = r.callARM64On(cpu, va, intArgs, fpArgs)
	}
	if err != nil {
		r.trapMu.RLock()
		tpName := r.trapNames[cpu.PC]
		if tpName == "" {
			tpName = r.jniFuncNames[cpu.PC]
		}
		r.trapMu.RUnlock()
		if tpName != "" {
			r.log("[jni-err] %s (0x%x): %v (PC=0x%x[%s] LR=0x%x)", symName, va, err, cpu.PC, tpName, cpu.X[30])
		} else {
			r.log("[jni-err] %s (0x%x): %v (PC=0x%x LR=0x%x)", symName, va, err, cpu.PC, cpu.X[30])
		}
		return vm.NullVal(), r.VM.NewThrowable("Ljava/lang/RuntimeException;", fmt.Sprintf("native %s: %v", symName, err))
	}
	if exc := r.getJNIExc(cpu); exc != nil {
		r.clearJNIExc(cpu)
		return vm.NullVal(), exc
	}

	switch m.ReturnType {
	case "V":
		return vm.NullVal(), nil
	case "Z":
		return vm.BoolVal((retInt & 0xff) != 0), nil
	case "B":
		return vm.IntVal(int32(int8(retInt))), nil
	case "C":
		return vm.IntVal(int32(uint16(retInt))), nil
	case "S":
		return vm.IntVal(int32(int16(retInt))), nil
	case "I":
		return vm.IntVal(int32(retInt)), nil
	case "J":
		return vm.LongVal(int64(retInt)), nil
	case "F":
		return vm.FloatVal(math.Float32frombits(uint32(retFP))), nil
	case "D":
		return vm.DoubleVal(math.Float64frombits(retFP)), nil
	default:
		return vm.RefVal(r.getObj(retInt)), nil
	}
}

func (r *Runtime) callARM64On(c *arm64.CPU, targetPC uint64, intArgs, fpArgs []uint64) (uint64, uint64, error) {
	savedX := c.X
	savedSP := c.SP
	savedPC := c.PC
	savedV := c.V
	savedN, savedZ, savedC, savedO := c.N, c.Z, c.C, c.O
	savedExclValid, savedExclAddr, savedExclVal, savedExclVal2 := c.ExclState()

	extraStack := 0
	if len(intArgs) > 8 {
		extraStack += (len(intArgs) - 8) * 8
	}
	if len(fpArgs) > 8 {
		extraStack += (len(fpArgs) - 8) * 8
	}
	frame := uint64((extraStack + 31) &^ 15)
	c.SP = (c.SP - frame) &^ 15

	for i := 0; i < len(intArgs) && i < 8; i++ {
		c.X[i] = intArgs[i]
	}
	for i := 0; i < len(fpArgs) && i < 8; i++ {
		c.V[i][0] = fpArgs[i]
		c.V[i][1] = 0
	}
	stOff := uint64(0)
	for i := 8; i < len(intArgs); i++ {
		r.Mem.Write64(c.SP+stOff, intArgs[i])
		stOff += 8
	}
	for i := 8; i < len(fpArgs); i++ {
		r.Mem.Write64(c.SP+stOff, fpArgs[i])
		stOff += 8
	}

	c.X[30] = mem.SentinelRet
	c.PC = targetPC
	err := c.RunUntil(mem.SentinelRet)
	retInt := c.X[0]
	retFP := c.V[0][0]

	c.X = savedX
	c.SP = savedSP
	c.PC = savedPC
	c.V = savedV
	c.N, c.Z, c.C, c.O = savedN, savedZ, savedC, savedO
	c.SetExclState(savedExclValid, savedExclAddr, savedExclVal, savedExclVal2)
	return retInt, retFP, err
}
