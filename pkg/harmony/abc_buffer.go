package harmony

import (
	"math"
	"strconv"
)

const maxArkBufferBytes = 16 << 20

type arkByteBuffer struct {
	data     []byte
	native   *napiBufferBacking
	view     *arkTypedArray
	dataView *arkDataView
	identity arkObjectIdentity
}

func (b *arkByteBuffer) objectIdentity() *arkObjectIdentity {
	b.identity.buffer = b
	return &b.identity
}

func (v pandaVal) byteBuffer() *arkByteBuffer {
	if v.object == nil {
		return nil
	}
	return v.object.buffer
}

func arkNumber(v pandaVal, limit int) (int, bool) {
	if v.kind != pvInt && v.kind != pvFloat {
		return 0, false
	}
	n, _ := v.asNumber()
	if n < 0 || n > float64(limit) || n != math.Trunc(n) {
		return 0, false
	}
	return int(n), true
}

func arkInt(n int) pandaVal { return pandaVal{kind: pvInt, i: int64(n)} }

func (ctx *pandaExecCtx) newByteBuffer(name string, args []pandaVal) pandaVal {
	fail := func() pandaVal {
		ctx.unsupported = "invalid or oversized " + name
		return pandaVal{}
	}
	if len(args) > 3 || name == "ArrayBuffer" && len(args) > 1 {
		return fail()
	}
	if name == "Uint8Array" && len(args) > 0 && args[0].s == "ArrayBuffer" && args[0].byteBuffer() != nil {
		data := args[0].byteBuffer().data
		begin, end := 0, len(data)
		if len(args) > 1 && args[1].kind != pvUndef {
			offset, ok := arkNumber(args[1], len(data))
			if !ok {
				return fail()
			}
			begin = offset
		}
		if len(args) > 2 && args[2].kind != pvUndef {
			length, ok := arkNumber(args[2], len(data)-begin)
			if !ok {
				return fail()
			}
			end = begin + length
		}
		return arkByteView(args[0], begin, end)
	}
	if len(args) > 1 {
		return fail()
	}
	var size int
	var source pandaVal
	if len(args) == 1 && args[0].kind != pvUndef {
		var ok bool
		source = args[0]
		switch {
		case name == "Uint8Array" && source.s == "array":
			size, ok = arkNumber(source.props["length"], maxArkBufferBytes)
		case name == "Uint8Array" && source.s == "Uint8Array" && source.byteBuffer() != nil:
			size, ok = len(source.byteBuffer().data), true
		default:
			size, ok = arkNumber(source, maxArkBufferBytes)
		}
		if !ok {
			return fail()
		}
	}
	if ctx.byteBufferBytes+size > 2*maxArkBufferBytes {
		return fail()
	}
	ctx.byteBufferBytes += size
	data := make([]byte, size)
	if source.s == "array" {
		for i := range data {
			data[i] = arkByte(source.props[strconv.Itoa(i)])
		}
	} else if source.s == "Uint8Array" && source.byteBuffer() != nil {
		copy(data, source.byteBuffer().data)
	}
	buffer := newArkArrayBuffer(data)
	if name == "Uint8Array" {
		return arkByteView(buffer, 0, size)
	}
	return buffer
}

func newArkArrayBuffer(data []byte) pandaVal {
	buffer := &arkByteBuffer{data: data}
	return pandaVal{kind: pvObj, s: "ArrayBuffer", object: buffer.objectIdentity(),
		props: map[string]pandaVal{"byteLength": arkInt(len(data))}}
}

func arkByteView(buffer pandaVal, begin, end int) pandaVal {
	return newArkTypedArray(buffer, typedUint8, end-begin, begin)
}

func arkByte(value pandaVal) byte {
	n, _ := value.asNumber()
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return 0
	}
	return byte(int(math.Mod(math.Trunc(n), 256)))
}

func arkByteIndex(key string) (int, bool) {
	i, err := strconv.Atoi(key)
	return i, err == nil && strconv.Itoa(i) == key
}

func (ctx *pandaExecCtx) setByteView(recv pandaVal, args []pandaVal) pandaVal {
	var offset int
	if recv.byteBuffer() == nil || len(args) < 1 || len(args) > 2 {
		ctx.unsupported = "invalid Uint8Array.set arguments"
		return pandaVal{}
	}
	if len(args) == 2 && args[1].kind != pvUndef {
		var ok bool
		offset, ok = arkNumber(args[1], len(recv.byteBuffer().data))
		if !ok {
			ctx.unsupported = "invalid Uint8Array.set offset"
			return pandaVal{}
		}
	}
	dst := recv.byteBuffer().data[offset:]
	src := args[0]
	switch {
	case src.s == "Uint8Array" && src.byteBuffer() != nil && len(src.byteBuffer().data) <= len(dst):
		copy(dst, src.byteBuffer().data)
	case src.s == "array":
		n, ok := arkNumber(src.props["length"], len(dst))
		if !ok {
			ctx.unsupported = "Uint8Array.set source exceeds view"
			return pandaVal{}
		}
		for i := 0; i < n; i++ {
			dst[i] = arkByte(src.props[strconv.Itoa(i)])
		}
	default:
		ctx.unsupported = "invalid Uint8Array.set source"
	}
	return pandaVal{}
}
