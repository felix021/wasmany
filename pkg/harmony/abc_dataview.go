package harmony

import (
	"encoding/binary"
	"math"
)

type arkDataView struct {
	buffer pandaVal
	offset int
	length int
}

func newArkDataView(buffer pandaVal, length, offset int) pandaVal {
	dv := &arkDataView{buffer: buffer, offset: offset, length: length}
	data := buffer.byteBuffer().data[offset : offset+length : offset+length]
	backing := &arkByteBuffer{data: data, dataView: dv}
	return pandaVal{
		kind:   pvObj,
		s:      "DataView",
		object: backing.objectIdentity(),
		props: map[string]pandaVal{
			"buffer":     buffer,
			"byteOffset": arkInt(offset),
			"byteLength": arkInt(length),
		},
	}
}

func (v pandaVal) isDataView() bool {
	return v.kind == pvObj && v.s == "DataView" && v.byteBuffer() != nil && v.byteBuffer().dataView != nil
}

func (ctx *pandaExecCtx) constructDataView(args []pandaVal) pandaVal {
	fail := func(msg string) pandaVal {
		ctx.unsupported = msg
		return pandaVal{}
	}
	if len(args) == 0 || len(args) > 3 || !args[0].isArrayBuffer() {
		return fail("invalid DataView buffer")
	}
	buf := args[0]
	total := len(buf.byteBuffer().data)
	offset := 0
	if len(args) > 1 && args[1].kind != pvUndef {
		off, ok := arkNumber(args[1], total)
		if !ok {
			return fail("DataView byteOffset out of range")
		}
		offset = off
	}
	length := total - offset
	if len(args) > 2 && args[2].kind != pvUndef {
		n, ok := arkNumber(args[2], total-offset)
		if !ok {
			return fail("DataView byteLength out of range")
		}
		length = n
	}
	return newArkDataView(buf, length, offset)
}

func (ctx *pandaExecCtx) dataViewCall(recv pandaVal, meth string, args []pandaVal) pandaVal {
	if !recv.isDataView() {
		ctx.unsupported = "DataView method called on incompatible receiver"
		return pandaVal{}
	}
	data := recv.byteBuffer().data
	isSet := len(meth) > 3 && meth[:3] == "set"
	isGet := len(meth) > 3 && meth[:3] == "get"
	if !isGet && !isSet {
		ctx.unsupported = "unsupported DataView." + meth
		return pandaVal{}
	}
	width := 0
	switch meth[3:] {
	case "Int8", "Uint8":
		width = 1
	case "Int16", "Uint16":
		width = 2
	case "Int32", "Uint32", "Float32":
		width = 4
	case "Float64", "BigInt64", "BigUint64":
		width = 8
	default:
		ctx.unsupported = "unsupported DataView." + meth
		return pandaVal{}
	}
	minArgs := 1
	if isSet {
		minArgs = 2
	}
	if len(args) < minArgs || len(data) < width {
		ctx.unsupported = "DataView access out of bounds"
		return pandaVal{}
	}
	offset, ok := arkNumber(args[0], len(data)-width)
	if !ok {
		ctx.unsupported = "DataView byteOffset out of bounds"
		return pandaVal{}
	}
	littleEndian := false
	endianIdx := 1
	if isSet {
		endianIdx = 2
	}
	if len(args) > endianIdx {
		littleEndian = args[endianIdx].truthy()
	}
	var order binary.ByteOrder = binary.BigEndian
	if littleEndian {
		order = binary.LittleEndian
	}
	slice := data[offset : offset+width]
	kind := meth[3:]

	if isGet {
		switch kind {
		case "Int8":
			return arkInt(int(int8(slice[0])))
		case "Uint8":
			return arkInt(int(slice[0]))
		case "Int16":
			return arkInt(int(int16(order.Uint16(slice))))
		case "Uint16":
			return arkInt(int(order.Uint16(slice)))
		case "Int32":
			return pandaVal{kind: pvInt, i: int64(int32(order.Uint32(slice)))}
		case "Uint32":
			return pandaVal{kind: pvInt, i: int64(order.Uint32(slice))}
		case "Float32":
			return pandaFloat(float64(math.Float32frombits(order.Uint32(slice))))
		case "Float64":
			return pandaFloat(math.Float64frombits(order.Uint64(slice)))
		case "BigInt64":
			return newArkBigInt64(order.Uint64(slice), true)
		case "BigUint64":
			return newArkBigInt64(order.Uint64(slice), false)
		}
	}

	val := args[1]
	if kind == "BigInt64" || kind == "BigUint64" {
		if val.kind != pvBigInt {
			ctx.unsupported = "DataView." + meth + " requires BigInt"
			return pandaVal{}
		}
		order.PutUint64(slice, val.bigIntLowWord())
		return pandaVal{}
	}
	if val.kind == pvBigInt {
		ctx.unsupported = "DataView." + meth + " cannot convert BigInt to number"
		return pandaVal{}
	}
	num, ok := val.asNumber()
	if !ok && val.kind != pvNull {
		num = math.NaN()
	}
	switch kind {
	case "Float32":
		order.PutUint32(slice, math.Float32bits(float32(num)))
	case "Float64":
		order.PutUint64(slice, math.Float64bits(num))
	default:
		var bits uint32
		if !math.IsNaN(num) && !math.IsInf(num, 0) {
			bits = uint32(int64(math.Mod(math.Trunc(num), 1<<32)))
		}
		switch width {
		case 1:
			slice[0] = byte(bits)
		case 2:
			order.PutUint16(slice, uint16(bits))
		case 4:
			order.PutUint32(slice, bits)
		}
	}
	return pandaVal{}
}
