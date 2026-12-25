package harmony

import (
	"encoding/binary"
	"math"
)

// Ark dynamic ISA, v12. Keep operand boundaries shared by inspection and
// execution. Unknown encodings stop decoding instead of scanning operands.
// https://github.com/openharmony/arkcompiler_runtime_core/blob/master/isa/isa.yaml
func arkWidth(ins []byte) int {
	switch ins[0] {
	case 0xae, 0xbf, 0xc0, 0x6c, 0xd5, 0x70, 0x6f, 0, 1, 2, 3, 4, 0x23, 0x24, 0x64, 0x65, 0x69, 0x6a, 0x6b:
		return 1
	case 0xc3, 0xc4, 0xcd, 0xce, 0xcf, 0x1d, 0x1e, 0x1c, 5, 9, 0x1f, 0x20, 0x21, 0x22, 0x29, 0x3c, 0x3d, 0x44, 0x4d, 0x4f, 0x51, 0x58, 0x59, 0x60, 0x61, 0x7b, 0x7c, 0x7d, 0x7e:
		return 2
	case 0xb9, 0x25, 0x26, 0x84, 0x15, 0x16, 0x17, 0x18, 0x19, 0x1a, 0x1b, 0x80, 0x37, 0xa, 0xb, 0xc, 0xd, 0xe, 0xf, 0x10, 0x11, 0x12, 0x13, 0x14, 0x27, 0x28, 0x2a, 0x2d, 0x3e, 0x45, 0x4e, 0x50, 0x8a, 0x8b, 0x9b:
		return 3
	case 0x46, 0xba, 0x38, 0x78, 0x3a, 0x85, 6, 7, 8, 0x2b, 0x2e, 0x31, 0x32, 0x3f, 0x42, 0x49, 0x4a, 0x73, 0xb6:
		return 4
	case 0x92, 0xbc, 0x86, 0xc8, 0x79, 0x83, 0x81, 0x88, 0x3b, 0x2c, 0x2f, 0x33, 0x34, 0x41, 0x43, 0x62, 0x7a, 0x8c, 0x90, 0x93, 0x94, 0x98, 0x9a, 0x9c, 0xdb, 0xdc:
		return 5
	case 0xcb, 0x89, 0x30, 0x74, 0x91:
		return 6
	case 0x75:
		return 10
	case 0x35, 0x63:
		return 9
	case 0xfd:
		if len(ins) > 1 && (ins[1] == 0xb || ins[1] >= 0xe && ins[1] <= 0x11) {
			return 4
		}
	case 0xfb:
		if len(ins) > 1 && ins[1] == 0x16 {
			return 4
		}
		if len(ins) > 1 && ins[1] >= 0x13 && ins[1] <= 0x15 {
			return 3
		}
	case 0xfe:
		if len(ins) > 1 && ins[1] == 0 {
			return 2
		}
		if len(ins) > 1 && ins[1] == 7 {
			return 3
		}
		if len(ins) > 1 && (ins[1] == 8 || ins[1] == 9) {
			return 4
		}
	}
	return 0
}

type lexicalEnv struct {
	parent *lexicalEnv
	slots  []pandaVal
}

func (v pandaVal) truthy() bool {
	switch v.kind {
	case pvUndef, pvNull:
		return false
	case pvBool, pvInt:
		return v.i != 0
	case pvFloat:
		return v.floatValue() != 0 && !math.IsNaN(v.floatValue())
	case pvStr, pvBigInt:
		return v.s != ""
	}
	return true
}

func pandaBool(b bool) pandaVal {
	if b {
		return pandaVal{kind: pvBool, i: 1}
	}
	return pandaVal{kind: pvBool}
}

// Object literal buffers contain tagged key/value pairs. The header counts
// tags and payloads separately. Reject unsupported entries atomically.
func (pf *PandaFile) literal(off uint32, array bool) (pandaVal, bool) {
	if off == 0 || uint64(off)+4 > uint64(len(pf.RawData)) {
		return pandaVal{}, false
	}
	b := pf.RawData[off:]
	count := binary.LittleEndian.Uint32(b)
	b = b[4:]
	if count%2 != 0 || (!array && count%4 != 0) || count > 16384 {
		return pandaVal{}, false
	}
	obj := pandaVal{kind: pvObj, props: map[string]pandaVal{}}
	if array {
		obj = emptyArray()
	}
	var key string
	for i := uint32(0); i < count/2; i++ {
		if len(b) < 2 {
			return pandaVal{}, false
		}
		tag := b[0]
		b = b[1:]
		var val pandaVal
		switch tag {
		case 0xff:
			val = pandaVal{kind: pvNull}
			b = b[1:]
		case 1:
			val = pandaBool(b[0] != 0)
			b = b[1:]
		case 2, 5:
			if len(b) < 4 {
				return pandaVal{}, false
			}
			word := binary.LittleEndian.Uint32(b)
			b = b[4:]
			if tag == 2 {
				val = pandaVal{kind: pvInt, i: int64(int32(word))}
			} else {
				if uint64(word) >= uint64(len(pf.RawData)) {
					return pandaVal{}, false
				}
				str, _ := readPandaString(pf.RawData, int(word))
				val = pandaVal{kind: pvStr, s: str}
			}
		case 4:
			if len(b) < 8 {
				return pandaVal{}, false
			}
			val = pandaFloat(math.Float64frombits(binary.LittleEndian.Uint64(b)))
			b = b[8:]
		default:
			return pandaVal{}, false
		}
		if array {
			obj.storeIndex(int(i), val)
		} else if i%2 == 0 {
			key = val.asString()
		} else {
			obj.props[key] = val
		}
	}
	return obj, true
}
