package frameworks

import (
	"github.com/felix021/wasmany/pkg/ios/nib"
	"github.com/felix021/wasmany/pkg/ios/objc"
)

func nibDecoder(rt *objc.Runtime, coder uint64) *nibInstance {
	if obj := rt.GetHostObj(coder); obj != nil {
		if instance, ok := obj.Data.(*nibInstance); ok && instance.current >= 0 {
			return instance
		}
	}
	return nil
}

func (e *Env) registerNibCoder() {
	rt := e.RT
	const cls = "NSCoder"
	e.checkNibClass(cls, "NSObject")
	rt.AddMethod("NSObject", "initWithCoder:", func(rt *objc.Runtime, self uint64, _ string) { rt.CPU.X[0] = self })
	rt.AddMethod(cls, "allowsKeyedCoding", func(rt *objc.Runtime, self uint64, _ string) { rt.CPU.X[0] = 1 })
	for _, selector := range []string{
		"containsValueForKey:", "decodeObjectForKey:", "decodeObjectOfClass:forKey:", "decodeObjectOfClasses:forKey:",
		"decodeBoolForKey:", "decodeIntegerForKey:", "decodeIntForKey:", "decodeInt32ForKey:", "decodeInt64ForKey:",
		"decodeFloatForKey:", "decodeDoubleForKey:", "decodeCGPointForKey:", "decodeCGSizeForKey:", "decodeCGRectForKey:",
	} {
		rt.AddMethod(cls, selector, func(rt *objc.Runtime, self uint64, sel string) {
			key := rt.CPU.X[2]
			expected := uint64(0)
			if sel == "decodeObjectOfClass:forKey:" || sel == "decodeObjectOfClasses:forKey:" {
				expected, key = rt.CPU.X[2], rt.CPU.X[3]
			}
			name := rt.GoString(key)
			v := nib.Value{Kind: nib.Nil}
			n := nibDecoder(rt, self)
			if n != nil {
				v = n.archive.Objects[n.current].Value(name)
			}
			rt.CPU.X[0] = 0
			switch sel {
			case "containsValueForKey:":
				rt.CPU.X[0] = boolInt(name != "" && v.Key == name)
			case "decodeObjectForKey:", "decodeObjectOfClass:forKey:", "decodeObjectOfClasses:forKey:":
				if n == nil {
					return
				}
				ptr := n.decodedObject(v)
				if expected == 0 || (sel == "decodeObjectOfClass:forKey:" && rt.IsKindOfClass(ptr, rt.ClassByAddr[expected])) {
					rt.CPU.X[0] = ptr
				} else if sel == "decodeObjectOfClasses:forKey:" {
					for _, cls := range e.ReadNSArray(expected) {
						if rt.IsKindOfClass(ptr, rt.ClassByAddr[cls]) {
							rt.CPU.X[0] = ptr
							break
						}
					}
				}
			case "decodeBoolForKey:":
				rt.CPU.X[0] = boolInt(v.Int() != 0)
			case "decodeFloatForKey:":
				rt.CPU.SetS(0, float32(v.Number()))
			case "decodeDoubleForKey:":
				rt.CPU.SetD(0, v.Number())
			case "decodeCGPointForKey:", "decodeCGSizeForKey:", "decodeCGRectForKey:":
				var parts [4]float64
				size := 2
				if sel == "decodeCGRectForKey:" {
					size = 4
				}
				v.Geometry(parts[:size])
				for i := 0; i < size; i++ {
					rt.CPU.SetD(uint32(i), parts[i])
				}
			default:
				rt.CPU.X[0] = uint64(v.Int())
			}
		})
	}
}

func (n *nibInstance) decodedObject(v nib.Value) uint64 {
	switch v.Kind {
	case nib.Reference:
		return n.ref(v)
	case nib.Data:
		return n.env.MakeNSData(v.Data)
	case nib.True, nib.False:
		return n.env.MakeNSNumberBool(v.Kind == nib.True)
	case nib.Float, nib.Double:
		return n.env.MakeNSNumberFloat(v.Number())
	case nib.Int8, nib.Int16, nib.Int32, nib.Int64:
		return n.env.MakeNSNumberInt(v.Int())
	default:
		return 0
	}
}
