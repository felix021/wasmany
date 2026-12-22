package rt

import (
	"encoding/binary"
	"slices"
	"unicode/utf16"

	"github.com/felix021/wasmany/pkg/android/vm"
)

const parcelClass = "Landroid/os/Parcel;"

// Primitive fields use byte positions. Object references for in-process
// operations live separately and cannot be exported as native wire bytes.
type parcelBuf struct {
	data []byte
	pos  int
	refs map[int]*vm.Object
}

func (b *parcelBuf) take(n int) []byte {
	if n < 0 || n > len(b.data)-b.pos {
		return nil
	}
	b.pos += n
	return b.data[b.pos-n : b.pos]
}

func (b *parcelBuf) reserve(n int) []byte {
	start := b.pos
	end := start + n
	if start < len(b.data) {
		for off := range b.refs {
			if off < end && off+4 > start {
				delete(b.refs, off)
			}
		}
	}
	if end > len(b.data) {
		b.data = slices.Grow(b.data, end-len(b.data))[:end]
	}
	b.pos = end
	return b.data[start:end]
}

func (b *parcelBuf) put32(x int32) { binary.LittleEndian.PutUint32(b.reserve(4), uint32(x)) }
func (b *parcelBuf) put64(x int64) { binary.LittleEndian.PutUint64(b.reserve(8), uint64(x)) }
func (b *parcelBuf) get32() int32 {
	if p := b.take(4); p != nil {
		return int32(binary.LittleEndian.Uint32(p))
	}
	return 0
}
func (b *parcelBuf) get64() int64 {
	if p := b.take(8); p != nil {
		return int64(binary.LittleEndian.Uint64(p))
	}
	return 0
}

func (b *parcelBuf) putRef(obj *vm.Object) {
	offset := b.pos
	b.put32(0)
	if obj != nil {
		if b.refs == nil {
			b.refs = make(map[int]*vm.Object)
		}
		b.refs[offset] = obj
	}
}

func (b *parcelBuf) putString(v *vm.VM, obj *vm.Object) {
	if obj == nil {
		b.put32(-1)
		return
	}
	units := obj.GetUTF16()
	if units == nil {
		units = utf16.Encode([]rune(v.GoString(obj)))
	}
	b.put32(int32(len(units)))
	raw := b.reserve((len(units)*2 + 5) &^ 3)
	for i, u := range units {
		binary.LittleEndian.PutUint16(raw[i*2:], u)
	}
	clear(raw[len(units)*2:])
}

func hasUnpairedUTF16Surrogate(units []uint16) bool {
	for i := 0; i < len(units); i++ {
		u := units[i]
		if u >= 0xD800 && u <= 0xDBFF {
			if i+1 < len(units) && units[i+1] >= 0xDC00 && units[i+1] <= 0xDFFF {
				i++
				continue
			}
			return true
		}
		if u >= 0xDC00 && u <= 0xDFFF {
			return true
		}
	}
	return false
}

func (b *parcelBuf) getString(v *vm.VM) *vm.Object {
	n := int(b.get32())
	if n < 0 || n > (len(b.data)-b.pos)/2 {
		return nil
	}
	raw := b.take((n*2 + 5) &^ 3)
	if raw == nil {
		return nil
	}
	if n == 0 {
		return v.NewString("")
	}
	allASCII := true
	for i := 0; i < n; i++ {
		if binary.LittleEndian.Uint16(raw[i*2:]) >= 0x80 {
			allASCII = false
			break
		}
	}
	if allASCII {
		var stack [128]byte
		buf := stack[:0]
		if n > len(stack) {
			buf = make([]byte, 0, n)
		}
		for i := 0; i < n; i++ {
			buf = append(buf, raw[i*2])
		}
		return v.NewString(string(buf))
	}
	units := make([]uint16, n)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(raw[i*2:])
	}
	obj := v.NewString(string(utf16.Decode(units)))
	if hasUnpairedUTF16Surrogate(units) {
		obj.SetUTF16(units)
	}
	return obj
}

func (b *parcelBuf) putBytes(p []byte) {
	b.put32(int32(len(p)))
	raw := b.reserve((len(p) + 3) &^ 3)
	copy(raw, p)
	clear(raw[len(p):])
}

func (b *parcelBuf) getBytes() ([]byte, bool) {
	if len(b.data)-b.pos < 4 {
		return nil, false
	}
	n := int(b.get32())
	if n < 0 || n > len(b.data)-b.pos {
		return nil, false
	}
	raw := b.take((n + 3) &^ 3)
	if raw == nil {
		return nil, false
	}
	return raw[:n], true
}

func (e *Env) registerParcel() {
	v := e.VM
	const str = "Ljava/lang/String;"
	v.RegisterHostClass(parcelClass, "Ljava/lang/Object;")
	v.RegisterNative(parcelClass, "obtain", "()"+parcelClass, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData(parcelClass, &parcelBuf{})), nil
	})
	bind := func(name, sig string, fn func(*parcelBuf, []vm.Val) (vm.Val, *vm.Object)) {
		v.RegisterNative(parcelClass, name, sig, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			b, _ := self.Data.(*parcelBuf)
			if b == nil {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalStateException;", "Parcel is not initialized")
			}
			return fn(b, args)
		})
	}
	write := func(name, sig string, fn func(*parcelBuf, vm.Val)) {
		bind(name, sig+"V", func(b *parcelBuf, a []vm.Val) (vm.Val, *vm.Object) { fn(b, a[0]); return vm.NullVal(), nil })
	}
	read := func(name, sig string, fn func(*parcelBuf) vm.Val) {
		bind(name, sig, func(b *parcelBuf, _ []vm.Val) (vm.Val, *vm.Object) { return fn(b), nil })
	}
	bind("recycle", "()V", func(b *parcelBuf, _ []vm.Val) (vm.Val, *vm.Object) { *b = parcelBuf{}; return vm.NullVal(), nil })
	read("dataSize", "()I", func(b *parcelBuf) vm.Val { return vm.IntVal(int32(len(b.data))) })
	read("dataPosition", "()I", func(b *parcelBuf) vm.Val { return vm.IntVal(int32(b.pos)) })
	read("dataAvail", "()I", func(b *parcelBuf) vm.Val { return vm.IntVal(int32(len(b.data) - b.pos)) })
	bind("setDataPosition", "(I)V", func(b *parcelBuf, a []vm.Val) (vm.Val, *vm.Object) {
		pos := int(a[0].Int())
		if pos < 0 || pos > len(b.data) {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "invalid Parcel position")
		}
		b.pos = pos
		return vm.NullVal(), nil
	})
	bind("marshall", "()[B", func(b *parcelBuf, _ []vm.Val) (vm.Val, *vm.Object) {
		if len(b.refs) != 0 {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/RuntimeException;", "Parcel contains in-process references")
		}
		return vm.RefVal(v.NewByteArray(b.data)), nil
	})
	for _, name := range []string{"unmarshall", "writeByteArray"} {
		bind(name, "([BII)V", func(b *parcelBuf, a []vm.Val) (vm.Val, *vm.Object) {
			if a[0].Ref == nil {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "null byte array")
			}
			p, off, n := a[0].Ref.Bytes(), int(a[1].Int()), int(a[2].Int())
			if off < 0 || n < 0 || off > len(p)-n {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/ArrayIndexOutOfBoundsException;", "invalid byte range")
			}
			if name == "unmarshall" {
				*b = parcelBuf{data: append(b.data[:0], p[off:off+n]...), pos: 0}
			} else {
				b.putBytes(p[off : off+n])
			}
			return vm.NullVal(), nil
		})
	}
	write("writeByteArray", "([B)", func(b *parcelBuf, x vm.Val) {
		if x.Ref == nil {
			b.put32(-1)
			return
		}
		b.putBytes(x.Ref.Bytes())
	})
	read("createByteArray", "()[B", func(b *parcelBuf) vm.Val {
		if obj := b.refs[b.pos]; obj != nil {
			b.take(4)
			return vm.RefVal(obj)
		}
		raw, ok := b.getBytes()
		if !ok {
			return vm.NullVal()
		}
		return vm.RefVal(v.NewByteArray(raw))
	})
	bind("readByteArray", "([B)V", func(b *parcelBuf, a []vm.Val) (vm.Val, *vm.Object) {
		data, ok := b.getBytes()
		if !ok || a[0].Ref == nil || len(data) != a[0].Ref.Len() {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/RuntimeException;", "bad array lengths")
		}
		copy(a[0].Ref.Bytes(), data)
		return vm.NullVal(), nil
	})
	for _, name := range []string{"String", "String16"} {
		write("write"+name, "("+str+")", func(b *parcelBuf, x vm.Val) { b.putString(v, x.Ref) })
		read("read"+name, "()"+str, func(b *parcelBuf) vm.Val { return vm.RefVal(b.getString(v)) })
	}
	write("writeInterfaceToken", "("+str+")", func(b *parcelBuf, x vm.Val) { b.putString(v, x.Ref) })
	for _, pair := range []struct{ name, desc string }{{"Int", "I"}, {"Long", "J"}, {"Float", "F"}, {"Double", "D"}, {"Byte", "B"}, {"Boolean", "Z"}} {
		write("write"+pair.name, "("+pair.desc+")", func(b *parcelBuf, x vm.Val) {
			switch pair.desc {
			case "J", "D":
				b.put64(x.I)
			case "B":
				b.put32(int32(int8(x.Int())))
			case "Z":
				b.put32(vm.BoolVal(x.Bool()).Int())
			default:
				b.put32(x.Int())
			}
		})
		read("read"+pair.name, "()"+pair.desc, func(b *parcelBuf) vm.Val {
			switch pair.desc {
			case "J", "D":
				return vm.LongVal(b.get64())
			case "B":
				return vm.IntVal(int32(int8(b.get32())))
			case "Z":
				return vm.BoolVal(b.get32() != 0)
			default:
				return vm.IntVal(b.get32())
			}
		})
	}
	bind("writeNoException", "()V", func(b *parcelBuf, _ []vm.Val) (vm.Val, *vm.Object) { b.put32(0); return vm.NullVal(), nil })
	bind("readException", "()V", func(b *parcelBuf, _ []vm.Val) (vm.Val, *vm.Object) {
		if b.get32() != 0 {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/RuntimeException;", v.GoString(b.getString(v)))
		}
		return vm.NullVal(), nil
	})
	for _, array := range []struct {
		name, desc string
		width      int
	}{
		{"String", str, 4}, {"Int", "I", 4}, {"Long", "J", 8}, {"Float", "F", 4}, {"Double", "D", 8}, {"Boolean", "Z", 4}, {"Char", "C", 4},
	} {
		write("write"+array.name+"Array", "(["+array.desc+")", func(b *parcelBuf, x vm.Val) {
			if x.Ref == nil {
				b.put32(-1)
				return
			}
			b.put32(int32(x.Ref.Len()))
			if array.desc == str {
				for _, s := range x.Ref.Refs() {
					b.putString(v, s)
				}
				return
			}
			dst := b.reserve(x.Ref.Len() * array.width)
			for i, x := range x.Ref.Ints() {
				if array.width == 8 {
					binary.LittleEndian.PutUint64(dst[8*i:], uint64(x))
				} else {
					binary.LittleEndian.PutUint32(dst[4*i:], uint32(x))
				}
			}
		})
		read("create"+array.name+"Array", "()["+array.desc, func(b *parcelBuf) vm.Val {
			if obj := b.refs[b.pos]; obj != nil {
				b.take(4)
				return vm.RefVal(obj)
			}
			if len(b.data)-b.pos < 4 {
				return vm.NullVal()
			}
			n := int(b.get32())
			if n < 0 || n > (len(b.data)-b.pos)/array.width {
				return vm.NullVal()
			}
			obj := v.NewArray("["+array.desc, n)
			if array.desc == str {
				for i := range obj.Refs() {
					obj.Refs()[i] = b.getString(v)
				}
			} else {
				for i := range obj.Ints() {
					if array.width == 8 {
						obj.Ints()[i] = b.get64()
					} else {
						obj.Ints()[i] = int64(b.get32())
					}
				}
			}
			return vm.RefVal(obj)
		})
	}
	for _, method := range [...]struct{ put, get, arg, ret string }{
		{"writeBundle", "readBundle", "(" + bundleClass + ")", "()" + bundleClass},
		{"writeBundle", "readBundle", "(" + bundleClass + ")", "(Ljava/lang/ClassLoader;)" + bundleClass},
		{"writeValue", "readValue", "(Ljava/lang/Object;)", "(Ljava/lang/ClassLoader;)Ljava/lang/Object;"},
		{"writeParcelable", "readParcelable", "(Landroid/os/Parcelable;I)", "(Ljava/lang/ClassLoader;)Landroid/os/Parcelable;"},
		{"writeParcelable", "readParcelable", "(Landroid/os/Parcelable;I)", "(Ljava/lang/ClassLoader;Ljava/lang/Class;)Ljava/lang/Object;"},
		{"writeTypedObject", "readTypedObject", "(Landroid/os/Parcelable;I)", "(Landroid/os/Parcelable$Creator;)Ljava/lang/Object;"},
		{"writeTypedList", "createTypedArrayList", "(Ljava/util/List;)", "(Landroid/os/Parcelable$Creator;)Ljava/util/ArrayList;"},
		{"writeTypedList", "createTypedArrayList", "(Ljava/util/List;I)", "(Landroid/os/Parcelable$Creator;)Ljava/util/ArrayList;"},
		{"writeTypedArray", "createTypedArray", "([Landroid/os/Parcelable;I)", "(Landroid/os/Parcelable$Creator;)[Ljava/lang/Object;"},
		{"writeStringList", "createStringArrayList", "(Ljava/util/List;)", "()Ljava/util/ArrayList;"},
	} {
		write(method.put, method.arg, func(b *parcelBuf, x vm.Val) { b.putRef(x.Ref) })
		read(method.get, method.ret, func(b *parcelBuf) vm.Val { obj := b.refs[b.pos]; b.take(4); return vm.RefVal(obj) })
	}
}
