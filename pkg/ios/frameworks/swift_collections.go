package frameworks

import (
	"encoding/binary"
	"math"
	"math/bits"
	"strconv"
	"strings"

	"github.com/felix021/wasmany/pkg/ios/mem"
	"github.com/felix021/wasmany/pkg/ios/objc"
)

const (
	swiftSetFromObjC     = "_$sSh10FoundationE36_unconditionallyBridgeFromObjectiveCyShyxGSo5NSSetCSgFZ"
	swiftSetForceObjC    = "_$sSh10FoundationE26_forceBridgeFromObjectiveC_6resultySo5NSSetC_ShyxGSgztFZ"
	swiftSetCondObjC     = "_$sSh10FoundationE34_conditionallyBridgeFromObjectiveC_6resultSbSo5NSSetC_ShyxGSgztFZ"
	swiftSetToObjC       = "_$sSh10FoundationE19_bridgeToObjectiveCSo5NSSetCyF"
	swiftStartBucket     = "_$ss10_HashTableV11startBucketAB0D0Vvg"
	swiftNextBucket      = "_$ss10_HashTableV10nextBucket5afterAB0D0VAF_tF"
	swiftSetStorageWords = 0x38

	swiftArrayFromObjC  = "_$sSa10FoundationE36_unconditionallyBridgeFromObjectiveCySayxGSo7NSArrayCSgFZ"
	swiftArrayForceObjC = "_$sSa10FoundationE26_forceBridgeFromObjectiveC_6resultySo7NSArrayC_SayxGSgztFZ"
	swiftArrayCondObjC  = "_$sSa10FoundationE34_conditionallyBridgeFromObjectiveC_6resultSbSo7NSArrayC_SayxGSgztFZ"
	swiftArrayToObjC    = "_$sSa10FoundationE19_bridgeToObjectiveCSo7NSArrayCyF"
	swiftStringType     = "_$sSSN"
	swiftArrayHeader    = 0x20
)

type swiftStringEncoder func(*objc.Runtime, string) (uint64, uint64)
type swiftStringDecoder func(*objc.Runtime, uint64, uint64) string

type swiftBridgeElementKind uint8

const (
	swiftElemUnsupported swiftBridgeElementKind = iota
	swiftElemString
	swiftElemURL
	swiftElemObjC
	swiftElemBool
	swiftElemInt8
	swiftElemUInt8
	swiftElemInt16
	swiftElemUInt16
	swiftElemInt32
	swiftElemUInt32
	swiftElemInt64
	swiftElemUInt64
	swiftElemFloat
	swiftElemDouble
)

type swiftElementCodec struct {
	kind   swiftBridgeElementKind
	stride uint64
	class  *objc.Class
}

func (e *Env) resolveSwiftElementCodec(element, stringMeta, urlMeta uint64) (swiftElementCodec, bool) {
	if element == 0 {
		return swiftElementCodec{}, false
	}
	rt := e.RT
	switch element {
	case stringMeta:
		return swiftElementCodec{kind: swiftElemString, stride: 16, class: rt.Classes["NSString"]}, true
	case urlMeta:
		return swiftElementCodec{kind: swiftElemURL, stride: 16, class: rt.Classes["NSURL"]}, true
	}
	if cls := rt.ClassByAddr[element]; cls != nil && !cls.IsMeta {
		return swiftElementCodec{kind: swiftElemObjC, stride: 8, class: cls}, true
	}
	symName := ""
	for name, addr := range rt.DataSymbols {
		if addr == element && strings.HasPrefix(name, "_$s") {
			symName = name
			break
		}
	}
	if symName == "" && rt.Img != nil && element >= mem.ImportBase && element < mem.ObjCImpBase && element%4 == 0 {
		if sym := rt.Img.ImportByID[uint32((element-mem.ImportBase)/4)]; sym != nil {
			symName = sym.Name
		}
	}
	numCls := rt.Classes["NSNumber"]
	switch symName {
	case "_$sSbN":
		return swiftElementCodec{kind: swiftElemBool, stride: 1, class: numCls}, true
	case "_$ss4Int8VN":
		return swiftElementCodec{kind: swiftElemInt8, stride: 1, class: numCls}, true
	case "_$ss5UInt8VN":
		return swiftElementCodec{kind: swiftElemUInt8, stride: 1, class: numCls}, true
	case "_$ss5Int16VN":
		return swiftElementCodec{kind: swiftElemInt16, stride: 2, class: numCls}, true
	case "_$ss6UInt16VN":
		return swiftElementCodec{kind: swiftElemUInt16, stride: 2, class: numCls}, true
	case "_$ss5Int32VN":
		return swiftElementCodec{kind: swiftElemInt32, stride: 4, class: numCls}, true
	case "_$ss6UInt32VN":
		return swiftElementCodec{kind: swiftElemUInt32, stride: 4, class: numCls}, true
	case "_$ss5Int64VN", "_$sSiN":
		return swiftElementCodec{kind: swiftElemInt64, stride: 8, class: numCls}, true
	case "_$ss6UInt64VN", "_$sSuN":
		return swiftElementCodec{kind: swiftElemUInt64, stride: 8, class: numCls}, true
	case "_$sSfN":
		return swiftElementCodec{kind: swiftElemFloat, stride: 4, class: numCls}, true
	case "_$sSdN":
		return swiftElementCodec{kind: swiftElemDouble, stride: 8, class: numCls}, true
	}
	return swiftElementCodec{}, false
}

func fnv1a64Bytes(b []byte) uint64 {
	const (
		offset64 = 14695981039346656037
		prime64  = 1099511628211
	)
	h := uint64(offset64)
	for _, c := range b {
		h ^= uint64(c)
		h *= prime64
	}
	if h == 0 {
		return 1
	}
	return h
}

func (e *Env) encodeSwiftElement(
	codec swiftElementCodec,
	item uint64,
	addr uint64,
	encode swiftStringEncoder,
) (hash uint64, dedupKey string, ok bool) {
	rt := e.RT
	if item == 0 || !rt.IsKindOfClass(item, codec.class) {
		return 0, "", false
	}
	switch codec.kind {
	case swiftElemString:
		s := rt.GoString(item)
		lo, hi := encode(rt, s)
		if addr != 0 {
			rt.Mem.Write64(addr, lo)
			rt.Mem.Write64(addr+8, hi)
		}
		return fnv1a64Bytes([]byte(s)), "S:" + s, true
	case swiftElemURL:
		u := e.urlString(item)
		if addr != 0 {
			writeSwiftBridgedReference(rt, addr, item)
		}
		return fnv1a64Bytes([]byte(u)), "U:" + u, true
	case swiftElemObjC:
		if addr != 0 {
			rt.Mem.Write64(addr, item)
		}
		h := rt.CallObjC(item, "hash")
		if h == 0 {
			h = item
		}
		if rt.IsKindOfClass(item, rt.NSStringClass) {
			s := rt.GoString(item)
			return fnv1a64Bytes([]byte(s)), "O:S:" + s, true
		}
		return h, "", true
	default:
		nv, valid := e.ReadNSNumber(item)
		if !valid {
			return 0, "", false
		}
		var raw [8]byte
		switch codec.kind {
		case swiftElemBool:
			b := uint8(0)
			if nv.IsBool && nv.IntVal != 0 || (!nv.IsBool && !nv.IsFloat && nv.IntVal != 0) || (nv.IsFloat && nv.FltVal != 0) {
				b = 1
			}
			if addr != 0 {
				rt.Mem.Write8(addr, b)
			}
			raw[0] = b
			return fnv1a64Bytes(raw[:1]), "B:" + strconv.Itoa(int(b)), true
		case swiftElemInt8:
			v := int8(nv.IntVal)
			if nv.IsFloat {
				v = int8(nv.FltVal)
			}
			if addr != 0 {
				rt.Mem.Write8(addr, uint8(v))
			}
			raw[0] = uint8(v)
			return fnv1a64Bytes(raw[:1]), "I8:" + strconv.Itoa(int(v)), true
		case swiftElemUInt8:
			v := uint8(nv.IntVal)
			if nv.IsFloat {
				v = uint8(nv.FltVal)
			}
			if addr != 0 {
				rt.Mem.Write8(addr, v)
			}
			raw[0] = v
			return fnv1a64Bytes(raw[:1]), "U8:" + strconv.Itoa(int(v)), true
		case swiftElemInt16:
			v := int16(nv.IntVal)
			if nv.IsFloat {
				v = int16(nv.FltVal)
			}
			if addr != 0 {
				rt.Mem.Write16(addr, uint16(v))
			}
			binary.LittleEndian.PutUint16(raw[:2], uint16(v))
			return fnv1a64Bytes(raw[:2]), "I16:" + strconv.Itoa(int(v)), true
		case swiftElemUInt16:
			v := uint16(nv.IntVal)
			if nv.IsFloat {
				v = uint16(nv.FltVal)
			}
			if addr != 0 {
				rt.Mem.Write16(addr, v)
			}
			binary.LittleEndian.PutUint16(raw[:2], v)
			return fnv1a64Bytes(raw[:2]), "U16:" + strconv.Itoa(int(v)), true
		case swiftElemInt32:
			v := int32(nv.IntVal)
			if nv.IsFloat {
				v = int32(nv.FltVal)
			}
			if addr != 0 {
				rt.Mem.Write32(addr, uint32(v))
			}
			binary.LittleEndian.PutUint32(raw[:4], uint32(v))
			return fnv1a64Bytes(raw[:4]), "I32:" + strconv.FormatInt(int64(v), 10), true
		case swiftElemUInt32:
			v := uint32(nv.IntVal)
			if nv.IsFloat {
				v = uint32(nv.FltVal)
			}
			if addr != 0 {
				rt.Mem.Write32(addr, v)
			}
			binary.LittleEndian.PutUint32(raw[:4], v)
			return fnv1a64Bytes(raw[:4]), "U32:" + strconv.FormatUint(uint64(v), 10), true
		case swiftElemInt64:
			v := nv.IntVal
			if nv.IsFloat {
				v = int64(nv.FltVal)
			}
			if addr != 0 {
				rt.Mem.Write64(addr, uint64(v))
			}
			binary.LittleEndian.PutUint64(raw[:8], uint64(v))
			return fnv1a64Bytes(raw[:8]), "I64:" + strconv.FormatInt(v, 10), true
		case swiftElemUInt64:
			v := uint64(nv.IntVal)
			if nv.IsFloat {
				v = uint64(nv.FltVal)
			}
			if addr != 0 {
				rt.Mem.Write64(addr, v)
			}
			binary.LittleEndian.PutUint64(raw[:8], v)
			return fnv1a64Bytes(raw[:8]), "U64:" + strconv.FormatUint(v, 10), true
		case swiftElemFloat:
			f := float32(nv.IntVal)
			if nv.IsFloat {
				f = float32(nv.FltVal)
			}
			bits32 := math.Float32bits(f)
			if addr != 0 {
				rt.Mem.Write32(addr, bits32)
			}
			binary.LittleEndian.PutUint32(raw[:4], bits32)
			return fnv1a64Bytes(raw[:4]), "F32:" + strconv.FormatUint(uint64(bits32), 16), true
		case swiftElemDouble:
			f := float64(nv.IntVal)
			if nv.IsFloat {
				f = nv.FltVal
			}
			bits64 := math.Float64bits(f)
			if addr != 0 {
				rt.Mem.Write64(addr, bits64)
			}
			binary.LittleEndian.PutUint64(raw[:8], bits64)
			return fnv1a64Bytes(raw[:8]), "F64:" + strconv.FormatUint(bits64, 16), true
		}
	}
	return 0, "", false
}

func (e *Env) decodeSwiftElementToObjC(
	codec swiftElementCodec,
	addr uint64,
	decode swiftStringDecoder,
) uint64 {
	rt := e.RT
	switch codec.kind {
	case swiftElemString:
		return rt.MakeNSString(decode(rt, rt.Mem.Read64(addr), rt.Mem.Read64(addr+8)))
	case swiftElemURL:
		return rt.Mem.Read64(addr)
	case swiftElemObjC:
		return rt.Mem.Read64(addr)
	case swiftElemBool:
		return e.MakeNSNumberBool(rt.Mem.Read8(addr)&1 != 0)
	case swiftElemInt8:
		return e.MakeNSNumberInt(int64(int8(rt.Mem.Read8(addr))))
	case swiftElemUInt8:
		return e.MakeNSNumberInt(int64(rt.Mem.Read8(addr)))
	case swiftElemInt16:
		return e.MakeNSNumberInt(int64(int16(rt.Mem.Read16(addr))))
	case swiftElemUInt16:
		return e.MakeNSNumberInt(int64(rt.Mem.Read16(addr)))
	case swiftElemInt32:
		return e.MakeNSNumberInt(int64(int32(rt.Mem.Read32(addr))))
	case swiftElemUInt32:
		return e.MakeNSNumberInt(int64(rt.Mem.Read32(addr)))
	case swiftElemInt64:
		return e.MakeNSNumberInt(int64(rt.Mem.Read64(addr)))
	case swiftElemUInt64:
		return e.MakeNSNumberInt(int64(rt.Mem.Read64(addr)))
	case swiftElemFloat:
		return e.MakeNSNumberFloat(float64(math.Float32frombits(rt.Mem.Read32(addr))))
	case swiftElemDouble:
		return e.MakeNSNumberFloat(math.Float64frombits(rt.Mem.Read64(addr)))
	}
	return 0
}

func swiftNextOccupiedBucket(rt *objc.Runtime, ptr, count, startFrom uint64) uint64 {
	if count == 0 || count&(count-1) != 0 || startFrom >= count {
		return count
	}
	numWords := (count-1)/64 + 1
	words, ok := rt.Mem.Slice(ptr, numWords*8)
	if !ok {
		return count
	}
	wIdx := startFrom / 64
	bit := startFrom % 64
	firstWord := binary.LittleEndian.Uint64(words[wIdx*8:]) & (^uint64(0) << bit)
	if firstWord != 0 {
		return min(wIdx*64+uint64(bits.TrailingZeros64(firstWord)), count)
	}
	for w := wIdx + 1; w < numWords; w++ {
		word := binary.LittleEndian.Uint64(words[w*8:])
		if word != 0 {
			return min(w*64+uint64(bits.TrailingZeros64(word)), count)
		}
	}
	return count
}

func (e *Env) registerSwiftSetBridge(
	stringMeta, urlMeta uint64,
	decode swiftStringDecoder,
	encode swiftStringEncoder,
) {
	rt := e.RT
	// A native Swift empty Set has one bucket and no occupied bits. A null
	// storage pointer is not an empty value for inlined Set operations.
	empty := rt.AllocDataSymbol("__swiftEmptySetSingleton", 0x40)
	loggedUnsupported := make(map[uint64]bool)

	bridgeSet := func(source, element uint64) (uint64, bool) {
		if source == 0 {
			return empty, true
		}
		obj := rt.GetHostObj(source)
		if obj == nil || !rt.IsKindOfClass(source, rt.Classes["NSSet"]) {
			return 0, false
		}
		items := e.ReadNSArray(source)
		if len(items) == 0 {
			return empty, true
		}
		codec, ok := e.resolveSwiftElementCodec(element, stringMeta, urlMeta)
		if !ok {
			if !loggedUnsupported[element] {
				rt.Log("[swift] NSSet bridge does not support element metadata %#x", element)
				loggedUnsupported[element] = true
			}
			return 0, false
		}
		type pendingElem struct {
			item uint64
			hash uint64
		}
		dedup := make([]pendingElem, 0, len(items))
		seenKeys := make(map[string]bool, len(items))
		for _, item := range items {
			h, key, valid := e.encodeSwiftElement(codec, item, 0, encode)
			if !valid {
				return 0, false
			}
			if key != "" {
				if seenKeys[key] {
					continue
				}
				seenKeys[key] = true
			} else {
				dup := false
				for _, prev := range dedup {
					if prev.item == item || rt.CallObjC(prev.item, "isEqual:", item) != 0 {
						dup = true
						break
					}
				}
				if dup {
					continue
				}
			}
			dedup = append(dedup, pendingElem{item: item, hash: h})
		}
		if len(dedup) == 0 {
			return empty, true
		}
		scale := uint8(1)
		for scale < 20 {
			buckets := 1 << scale
			capVal := (buckets * 3) / 4
			if capVal < 1 {
				capVal = 1
			}
			if capVal >= len(dedup) && buckets > len(dedup) {
				break
			}
			scale++
		}
		buckets := uint64(1) << scale
		capVal := (buckets * 3) / 4
		if capVal < 1 {
			capVal = 1
		}
		wordCount := (buckets + 63) / 64
		storage := rt.Mem.Calloc(1, swiftSetStorageWords+wordCount*8)
		rawElements := rt.Mem.Calloc(buckets, codec.stride)
		if storage == 0 || rawElements == 0 {
			return 0, false
		}
		rt.Mem.Write64(storage+0x00, element)
		rt.Mem.Write64(storage+0x10, uint64(len(dedup)))
		rt.Mem.Write64(storage+0x18, capVal)
		rt.Mem.Write8(storage+0x20, scale)
		rt.Mem.Write64(storage+0x28, 0) // _seed = 0 aligns with FNV-1a Hasher(_seed: 0)
		rt.Mem.Write64(storage+0x30, rawElements)

		mask := buckets - 1
		for _, entry := range dedup {
			b := entry.hash & mask
			for {
				wAddr := storage + swiftSetStorageWords + (b/64)*8
				wVal := rt.Mem.Read64(wAddr)
				bit := uint64(1) << (b % 64)
				if wVal&bit == 0 {
					rt.Mem.Write64(wAddr, wVal|bit)
					_, _, _ = e.encodeSwiftElement(codec, entry.item, rawElements+b*codec.stride, encode)
					break
				}
				b = (b + 1) & mask
			}
		}
		return storage, true
	}

	rt.RegisterSymbol(swiftSetFromObjC, func(rt *objc.Runtime) {
		storage, _ := bridgeSet(rt.CPU.X[0], rt.CPU.X[1])
		rt.CPU.X[0] = storage
	})
	rt.RegisterSymbol(swiftSetForceObjC, func(rt *objc.Runtime) {
		source, resultPtr, element := rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2]
		storage, _ := bridgeSet(source, element)
		if resultPtr != 0 {
			rt.Mem.Write64(resultPtr, storage)
		}
	})
	rt.RegisterSymbol(swiftSetCondObjC, func(rt *objc.Runtime) {
		source, resultPtr, element := rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2]
		storage, ok := bridgeSet(source, element)
		if resultPtr != 0 {
			if ok {
				rt.Mem.Write64(resultPtr, storage)
			} else {
				rt.Mem.Write64(resultPtr, 0)
			}
		}
		rt.CPU.X[0] = boolInt(ok && storage != 0)
	})
	rt.RegisterSymbol(swiftSetToObjC, func(rt *objc.Runtime) {
		// In Swift ARM64 swiftcc: X20 = swiftself (storage), X0 = Element.Type.
		// Also accept direct (X0 = storage, X1 = Element.Type) callers.
		storage, element := rt.CPU.X[20], rt.CPU.X[0]
		if storage == 0 || (storage != empty && (storage < mem.HeapBase || storage >= mem.HeapBase+mem.HeapSize)) {
			storage, element = rt.CPU.X[0], rt.CPU.X[1]
		}
		if storage == 0 || storage == empty || rt.Mem.Read64(storage+0x10) == 0 {
			rt.CPU.X[0] = rt.AllocHostObj("NSSet", &nsArrayData{})
			return
		}
		if element == 0 {
			element = rt.Mem.Read64(storage)
		}
		codec, ok := e.resolveSwiftElementCodec(element, stringMeta, urlMeta)
		if !ok {
			rt.CPU.X[0] = rt.AllocHostObj("NSSet", &nsArrayData{})
			return
		}
		scale := rt.Mem.Read8(storage + 0x20)
		rawElements := rt.Mem.Read64(storage + 0x30)
		if scale > 20 || rawElements == 0 {
			rt.CPU.X[0] = rt.AllocHostObj("NSSet", &nsArrayData{})
			return
		}
		buckets := uint64(1) << scale
		count := rt.Mem.Read64(storage + 0x10)
		items := make([]uint64, 0, min(count, buckets))
		wordsPtr := storage + swiftSetStorageWords
		for b := swiftNextOccupiedBucket(rt, wordsPtr, buckets, 0); b < buckets; b = swiftNextOccupiedBucket(rt, wordsPtr, buckets, b+1) {
			if obj := e.decodeSwiftElementToObjC(codec, rawElements+b*codec.stride, decode); obj != 0 {
				items = append(items, obj)
			}
		}
		rt.CPU.X[0] = rt.AllocHostObj("NSSet", &nsArrayData{Items: items})
	})

	rt.RegisterSymbol(swiftStartBucket, func(rt *objc.Runtime) {
		// Swift passes _HashTable as a bitmap pointer and a bucket mask.
		ptr, count := rt.CPU.X[0], rt.CPU.X[1]+1
		rt.CPU.X[0] = swiftNextOccupiedBucket(rt, ptr, count, 0)
	})
	rt.RegisterSymbol(swiftNextBucket, func(rt *objc.Runtime) {
		// _HashTable.nextBucket(after:): X0 = after.offset, X1 = words, X2 = bucketMask.
		after, ptr, count := rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2]+1
		rt.CPU.X[0] = swiftNextOccupiedBucket(rt, ptr, count, after+1)
	})
}

func (e *Env) registerSwiftArrayBridge(
	stringMeta, urlMeta uint64,
	decode swiftStringDecoder,
	encode swiftStringEncoder,
) {
	rt := e.RT
	empty := rt.AllocDataSymbol("__swiftEmptyArrayStorage", swiftArrayHeader)
	loggedUnsupported := make(map[uint64]bool)

	bridgeArray := func(source, element uint64) (uint64, bool) {
		if source != 0 {
			cls := rt.GetObjectClass(source)
			if cls == nil || (cls.Name != "NSConstantArray" && !rt.IsKindOfClass(source, rt.Classes["NSArray"])) {
				return 0, false
			}
		}
		items := e.ReadNSArray(source)
		if len(items) == 0 {
			return empty, true
		}
		codec, ok := e.resolveSwiftElementCodec(element, stringMeta, urlMeta)
		if !ok {
			if !loggedUnsupported[element] {
				rt.Log("[swift] NSArray bridge does not support element metadata %#x", element)
				loggedUnsupported[element] = true
			}
			return 0, false
		}
		for _, item := range items {
			if !rt.IsKindOfClass(item, codec.class) {
				return 0, false
			}
		}
		n := uint64(len(items))
		storage := makeSwiftNativeArray(rt, n, codec.stride)
		if storage == 0 {
			return 0, false
		}
		rt.Mem.Write64(storage, element)
		for i, item := range items {
			addr := storage + swiftArrayHeader + codec.stride*uint64(i)
			if _, _, ok := e.encodeSwiftElement(codec, item, addr, encode); !ok {
				return 0, false
			}
		}
		return storage, true
	}

	rt.RegisterSymbol(swiftArrayFromObjC, func(rt *objc.Runtime) {
		storage, _ := bridgeArray(rt.CPU.X[0], rt.CPU.X[1])
		rt.CPU.X[0] = storage
	})
	rt.RegisterSymbol(swiftArrayForceObjC, func(rt *objc.Runtime) {
		source, resultPtr, element := rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2]
		storage, _ := bridgeArray(source, element)
		if resultPtr != 0 {
			rt.Mem.Write64(resultPtr, storage)
		}
	})
	rt.RegisterSymbol(swiftArrayCondObjC, func(rt *objc.Runtime) {
		source, resultPtr, element := rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2]
		storage, ok := bridgeArray(source, element)
		if resultPtr != 0 {
			if ok {
				rt.Mem.Write64(resultPtr, storage)
			} else {
				rt.Mem.Write64(resultPtr, 0)
			}
		}
		rt.CPU.X[0] = boolInt(ok && storage != 0)
	})
	rt.RegisterSymbol(swiftArrayToObjC, func(rt *objc.Runtime) {
		storage, element := rt.CPU.X[20], rt.CPU.X[0]
		if storage == 0 || (storage != empty && (storage < mem.HeapBase || storage >= mem.HeapBase+mem.HeapSize)) {
			storage, element = rt.CPU.X[0], rt.CPU.X[1]
		}
		if storage == 0 || storage == empty {
			rt.CPU.X[0] = e.MakeNSArray(nil)
			return
		}
		count := rt.Mem.Read64(storage + 0x10)
		if count == 0 || count > 1<<20 {
			rt.CPU.X[0] = e.MakeNSArray(nil)
			return
		}
		if element == 0 {
			element = rt.Mem.Read64(storage)
		}
		codec, ok := e.resolveSwiftElementCodec(element, stringMeta, urlMeta)
		if !ok {
			rt.CPU.X[0] = e.MakeNSArray(nil)
			return
		}
		items := make([]uint64, 0, count)
		for i := uint64(0); i < count; i++ {
			addr := storage + swiftArrayHeader + i*codec.stride
			items = append(items, e.decodeSwiftElementToObjC(codec, addr, decode))
		}
		rt.CPU.X[0] = e.MakeNSArray(items)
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
		for name, addr := range rt.DataSymbols {
			if addr == meta {
				if s, ok := swiftScalarDescription(rt, name, self); ok {
					rt.CPU.X[0], rt.CPU.X[1] = encode(rt, s)
					return
				}
			}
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
