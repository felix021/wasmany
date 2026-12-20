package harmony

import (
	"encoding/binary"
	"math"
)

const (
	typedInt8 = iota
	typedUint8
	typedUint8Clamped
	typedInt16
	typedUint16
	typedInt32
	typedUint32
	typedFloat32
	typedFloat64
	typedBigInt64
	typedBigUint64
)

var arkTypedArrayTypes = [...]struct {
	name string
	size int
}{
	{"Int8Array", 1}, {"Uint8Array", 1}, {"Uint8ClampedArray", 1},
	{"Int16Array", 2}, {"Uint16Array", 2}, {"Int32Array", 4},
	{"Uint32Array", 4}, {"Float32Array", 4}, {"Float64Array", 8},
	{"BigInt64Array", 8}, {"BigUint64Array", 8},
}

type arkTypedArray struct {
	buffer pandaVal
	kind   int
	count  int
	offset int
}

func newArkTypedArray(buffer pandaVal, kind, count, offset int) pandaVal {
	spec := arkTypedArrayTypes[kind]
	length := count * spec.size
	view := &arkTypedArray{buffer: buffer, kind: kind, count: count, offset: offset}
	data := buffer.byteBuffer().data[offset : offset+length : offset+length]
	backing := &arkByteBuffer{data: data, view: view}
	return pandaVal{kind: pvObj, s: spec.name, object: backing.objectIdentity(),
		props: map[string]pandaVal{
			"buffer": buffer, "byteOffset": arkInt(offset), "byteLength": arkInt(length), "length": arkInt(count),
		}}
}

func (v pandaVal) isArrayBuffer() bool {
	return v.kind == pvObj && v.s == "ArrayBuffer" && v.byteBuffer() != nil
}
func (v pandaVal) isTypedArray() bool { return v.byteBuffer() != nil && v.byteBuffer().view != nil }

func (v pandaVal) loadTypedElement(index int) pandaVal {
	view := v.byteBuffer().view
	if index < 0 || index >= view.count {
		return pandaVal{}
	}
	le := binary.LittleEndian
	data := v.byteBuffer().data[index*arkTypedArrayTypes[view.kind].size:]
	switch view.kind {
	case typedInt8:
		return arkInt(int(int8(data[0])))
	case typedUint8, typedUint8Clamped:
		return arkInt(int(data[0]))
	case typedInt16:
		return arkInt(int(int16(le.Uint16(data))))
	case typedUint16:
		return arkInt(int(le.Uint16(data)))
	case typedInt32:
		return pandaVal{kind: pvInt, i: int64(int32(le.Uint32(data)))}
	case typedUint32:
		return pandaVal{kind: pvInt, i: int64(le.Uint32(data))}
	case typedFloat32:
		return pandaFloat(float64(math.Float32frombits(le.Uint32(data))))
	case typedFloat64:
		return pandaFloat(math.Float64frombits(le.Uint64(data)))
	case typedBigInt64:
		return newArkBigInt64(le.Uint64(data), true)
	case typedBigUint64:
		return newArkBigInt64(le.Uint64(data), false)
	}
	return pandaVal{}
}

func (v pandaVal) storeTypedElement(index int, value pandaVal) bool {
	view := v.byteBuffer().view
	if index < 0 || index >= view.count {
		return true
	}
	width := arkTypedArrayTypes[view.kind].size
	data := v.byteBuffer().data[index*width : index*width+width]
	le := binary.LittleEndian
	if view.kind == typedBigInt64 || view.kind == typedBigUint64 {
		if value.kind != pvBigInt {
			return false
		}
		le.PutUint64(data, value.bigIntLowWord())
		return true
	}
	if value.kind == pvBigInt {
		return false
	}
	number, ok := value.asNumber()
	if !ok && value.kind != pvNull {
		number = math.NaN()
	}
	switch view.kind {
	case typedUint8Clamped:
		if math.IsNaN(number) {
			number = 0
		}
		data[0] = byte(math.RoundToEven(max(0, min(255, number))))
	case typedFloat32:
		le.PutUint32(data, math.Float32bits(float32(number)))
	case typedFloat64:
		le.PutUint64(data, math.Float64bits(number))
	default:
		var bits uint32
		if !math.IsNaN(number) && !math.IsInf(number, 0) {
			bits = uint32(int64(math.Mod(math.Trunc(number), 1<<32)))
		}
		switch width {
		case 1:
			data[0] = byte(bits)
		case 2:
			le.PutUint16(data, uint16(bits))
		case 4:
			le.PutUint32(data, bits)
		}
	}
	return true
}
