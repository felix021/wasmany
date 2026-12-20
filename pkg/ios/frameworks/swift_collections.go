package frameworks

import (
	"encoding/binary"
	"math/bits"
	"strconv"
	"strings"

	"github.com/felix021/wasmany/pkg/ios/mem"
	"github.com/felix021/wasmany/pkg/ios/objc"
)

const (
	swiftSetFromObjC = "_$sSh10FoundationE36_unconditionallyBridgeFromObjectiveCyShyxGSo5NSSetCSgFZ"
	swiftStartBucket = "_$ss10_HashTableV11startBucketAB0D0Vvg"
)

func (e *Env) registerSwiftSetBridge() {
	rt := e.RT
	// A native Swift empty Set has one bucket and no occupied bits. A null
	// storage pointer is not an empty value for inlined Set operations.
	empty := rt.AllocDataSymbol("__swiftEmptySetSingleton", 0x40)
	loggedUnsupported := false
	rt.RegisterSymbol(swiftSetFromObjC, func(rt *objc.Runtime) {
		source := rt.CPU.X[0]
		rt.CPU.X[0] = 0
		if source != 0 {
			obj := rt.GetHostObj(source)
			if obj == nil || !rt.IsKindOfClass(source, rt.Classes["NSSet"]) {
				return
			}
			elements, ok := obj.Data.(*nsArrayData)
			if !ok || len(elements.Items) != 0 {
				if !loggedUnsupported {
					rt.Log("[swift] NSSet bridge currently supports empty sets")
					loggedUnsupported = true
				}
				return
			}
		}
		rt.CPU.X[0] = empty
	})
	rt.RegisterSymbol(swiftStartBucket, func(rt *objc.Runtime) {
		// Swift passes _HashTable as a bitmap pointer and a bucket mask.
		ptr, count := rt.CPU.X[0], rt.CPU.X[1]+1
		rt.CPU.X[0] = count
		if count == 0 || count&(count-1) != 0 {
			return
		}
		words, ok := rt.Mem.Slice(ptr, ((count-1)/64+1)*8)
		if !ok {
			return
		}
		for i := 0; i < len(words); i += 8 {
			word := binary.LittleEndian.Uint64(words[i:])
			if word != 0 {
				rt.CPU.X[0] = min(uint64(i)*8+uint64(bits.TrailingZeros64(word)), count)
				return
			}
		}
	})
}

const (
	swiftArrayFromObjC = "_$sSa10FoundationE36_unconditionallyBridgeFromObjectiveCySayxGSo7NSArrayCSgFZ"
	swiftStringType    = "_$sSSN"
	swiftArrayHeader   = 0x20
)

type swiftStringEncoder func(*objc.Runtime, string) (uint64, uint64)
type swiftStringDecoder func(*objc.Runtime, uint64, uint64) string

func (e *Env) registerSwiftArrayBridge(stringMeta, urlMeta uint64, encode swiftStringEncoder) {
	rt := e.RT
	empty := rt.AllocDataSymbol("__swiftEmptyArrayStorage", swiftArrayHeader)
	loggedUnsupported := make(map[uint64]bool)
	rt.RegisterSymbol(swiftArrayFromObjC, func(rt *objc.Runtime) {
		source, element := rt.CPU.X[0], rt.CPU.X[1]
		rt.CPU.X[0] = 0
		if source != 0 {
			cls := rt.GetObjectClass(source)
			if cls == nil || (cls.Name != "NSConstantArray" && !rt.IsKindOfClass(source, rt.Classes["NSArray"])) {
				return
			}
		}
		items := e.ReadNSArray(source)
		if len(items) == 0 {
			rt.CPU.X[0] = empty
			return
		}

		var itemClass *objc.Class
		switch element {
		case stringMeta:
			itemClass = rt.Classes["NSString"]
		case urlMeta:
			itemClass = rt.Classes["NSURL"]
		default:
			if !loggedUnsupported[element] {
				rt.Log("[swift] NSArray bridge does not support element metadata %#x", element)
				loggedUnsupported[element] = true
			}
			return
		}
		for _, item := range items {
			if !rt.IsKindOfClass(item, itemClass) {
				return
			}
		}

		// Both supported value types have a 16-byte element stride and a
		// trailing element buffer immediately after the native array header.
		n := uint64(len(items))
		storage := makeSwiftNativeArray(rt, n, 16)
		if storage == 0 {
			return
		}
		for i, item := range items {
			addr := storage + swiftArrayHeader + 16*uint64(i)
			if element == stringMeta {
				lo, hi := encode(rt, rt.GoString(item))
				rt.Mem.Write64(addr, lo)
				rt.Mem.Write64(addr+8, hi)
			} else {
				writeSwiftBridgedReference(rt, addr, item)
			}
		}
		rt.CPU.X[0] = storage
	})
}

func makeSwiftNativeArray(rt *objc.Runtime, count, stride uint64) uint64 {
	storage := rt.Mem.Calloc(1, swiftArrayHeader+stride*count)
	if storage != 0 {
		rt.Mem.Write64(storage+0x10, count)
		rt.Mem.Write64(storage+0x18, count<<1)
	}
	return storage
}

// The protocol thunk receives a metadata import in X0 and an indirect
// value in X20. Read only the scalar width, including for stack temporaries.
func swiftScalarDescription(rt *objc.Runtime, typ string, addr uint64) (string, bool) {
	m := rt.Mem
	switch typ {
	case "_$sSbN":
		return strconv.FormatBool(m.Read8(addr)&1 != 0), true
	case "_$ss4Int8VN":
		return strconv.FormatInt(int64(int8(m.Read8(addr))), 10), true
	case "_$ss5Int16VN":
		return strconv.FormatInt(int64(int16(m.Read16(addr))), 10), true
	case "_$ss5Int32VN":
		return strconv.FormatInt(int64(int32(m.Read32(addr))), 10), true
	case "_$ss5Int64VN", "_$sSiN":
		return strconv.FormatInt(int64(m.Read64(addr)), 10), true
	case "_$ss5UInt8VN":
		return strconv.FormatUint(uint64(m.Read8(addr)), 10), true
	case "_$ss6UInt16VN":
		return strconv.FormatUint(uint64(m.Read16(addr)), 10), true
	case "_$ss6UInt32VN":
		return strconv.FormatUint(uint64(m.Read32(addr)), 10), true
	case "_$ss6UInt64VN", "_$sSuN":
		return strconv.FormatUint(m.Read64(addr), 10), true
	}
	return "", false
}

func (e *Env) registerSwiftStringOperations(decode swiftStringDecoder, encode swiftStringEncoder) {
	logged := false
	e.RT.RegisterSymbol("_$ss23CustomStringConvertibleP11descriptionSSvgTj", func(rt *objc.Runtime) {
		meta, self := rt.CPU.X[0], rt.CPU.X[20]
		if meta == rt.DataSymbols[swiftStringType] {
			rt.CPU.X[0], rt.CPU.X[1] = rt.Mem.Read64(self), rt.Mem.Read64(self+8)
			return
		}
		if rt.Img != nil && meta >= mem.ImportBase && meta < mem.ObjCImpBase && meta%4 == 0 {
			if sym := rt.Img.ImportByID[uint32((meta-mem.ImportBase)/4)]; sym != nil {
				if s, ok := swiftScalarDescription(rt, sym.Name, self); ok {
					rt.CPU.X[0], rt.CPU.X[1] = encode(rt, s)
					return
				}
			}
		}
		if !logged {
			rt.Log("[swift] unsupported CustomStringConvertible metadata")
			logged = true
		}
		rt.CPU.X[0], rt.CPU.X[1] = encode(rt, "")
	})
	e.RT.RegisterSymbol("_$sSS9hasSuffixySbSSF", func(rt *objc.Runtime) {
		suffix := decode(rt, rt.CPU.X[0], rt.CPU.X[1])
		self := decode(rt, rt.CPU.X[2], rt.CPU.X[3])
		rt.CPU.X[0] = uint64(boolInt(strings.HasSuffix(self, suffix)))
	})
	const cString = "_$sSy10FoundationE7cString5usingSays4Int8VGSgSSAAE8EncodingV_tF"
	e.RT.RegisterSymbol(cString, func(rt *objc.Runtime) {
		encodingPtr, self := rt.CPU.X[0], rt.CPU.X[20]
		rt.CPU.X[0] = 0
		if self == 0 || rt.CPU.X[1] != rt.DataSymbols[swiftStringType] {
			return
		}
		// The imported Swift String.Encoding is passed indirectly. Preserve
		// StringProtocol's nil result for encodings we cannot represent.
		encoding := rt.Mem.Read64(encodingPtr)
		switch encoding {
		case 1, 4, 5:
		default:
			return
		}
		s := decode(rt, rt.Mem.Read64(self), rt.Mem.Read64(self+8))
		data, err := stringFileBytes(s, encoding)
		if err != nil {
			return
		}
		data = append(data, 0)
		storage := makeSwiftNativeArray(rt, uint64(len(data)), 1)
		if storage != 0 {
			_ = rt.Mem.WriteBytes(storage+swiftArrayHeader, data)
		}
		rt.CPU.X[0] = storage
	})
}
