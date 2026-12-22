// Package nib reads the indexed binary archives used by compiled UIKit nibs.
package nib

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
)

type Kind byte

const (
	Int8 Kind = iota
	Int16
	Int32
	Int64
	True
	False
	Float
	Double
	Data
	Nil
	Reference
)

type Value struct {
	Key  string
	Kind Kind
	bits uint64
	Data []byte
}

func (v Value) Int() int64 {
	switch v.Kind {
	case True:
		return 1
	case Int8:
		return int64(int8(v.bits))
	case Int16:
		return int64(int16(v.bits))
	case Int32:
		return int64(int32(v.bits))
	case Int64:
		return int64(v.bits)
	case Float, Double:
		return int64(v.Number())
	default:
		return 0
	}
}

func (v Value) Number() float64 {
	switch v.Kind {
	case Float:
		return float64(math.Float32frombits(uint32(v.bits)))
	case Double:
		return math.Float64frombits(v.bits)
	}
	return float64(v.Int())
}

func (v Value) Object() (int, bool) {
	return int(v.bits), v.Kind == Reference
}

// Geometry is an NSCoder data value containing a numeric marker and packed
// little-endian CGFloat components.
func (v Value) Geometry(out []float64) bool {
	if v.Kind != Data || len(v.Data) < 1 {
		return false
	}
	width := 0
	switch v.Data[0] {
	case 6:
		width = 4
	case 7:
		width = 8
	}
	if width == 0 || len(v.Data) != 1+len(out)*width {
		return false
	}
	parts := v.Data[1:]
	for i := range out {
		if width == 4 {
			out[i] = float64(math.Float32frombits(binary.LittleEndian.Uint32(parts)))
		} else {
			out[i] = math.Float64frombits(binary.LittleEndian.Uint64(parts))
		}
		if math.IsNaN(out[i]) || math.IsInf(out[i], 0) {
			return false
		}
		parts = parts[width:]
	}
	return true
}

type Object struct {
	Class  string
	Values []Value
}

func (obj Object) Value(key string) Value {
	for _, v := range obj.Values {
		if v.Key == key {
			return v
		}
	}
	return Value{Kind: Nil}
}

type Archive struct {
	Objects []Object
}

type reader struct {
	data   []byte
	failed bool
}

func (r *reader) take(n int) []byte {
	if n < 0 || n > len(r.data) {
		r.failed = true
		return nil
	}
	b := r.data[:n]
	r.data = r.data[n:]
	return b
}

func (r *reader) little(n int) uint64 {
	var v uint64
	for i, b := range r.take(n) {
		v |= uint64(b) << (8 * i)
	}
	return v
}

// NIBArchive puts the end marker on the final, rather than the intermediate,
// byte of a 7-bit integer. Array indexes and table lengths fit in uint32.
func (r *reader) varint() int {
	var v uint64
	for shift := 0; shift < 35; shift += 7 {
		b := r.little(1)
		v |= (b & 127) << shift
		if b&128 != 0 && v <= math.MaxInt32 {
			return int(v)
		}
		if r.failed {
			break
		}
	}
	r.failed = true
	return 0
}

func Decode(data []byte) (*Archive, error) {
	if len(data) >= 8 && string(data[:8]) == "bplist00" {
		return decodeKeyedArchive(data)
	}
	const header = 50
	if len(data) < header || string(data[:10]) != "NIBArchive" || binary.LittleEndian.Uint32(data[10:]) != 1 {
		return nil, fmt.Errorf("unsupported NIBArchive header")
	}
	var tables [4]reader
	var counts [4]int
	var starts [5]int
	starts[4] = len(data)
	for i := range tables {
		n := 18 + i*8
		counts[i] = int(binary.LittleEndian.Uint32(data[n:]))
		starts[i] = int(binary.LittleEndian.Uint32(data[n+4:]))
		if starts[i] < header || starts[i] > len(data) || (i > 0 && starts[i] < starts[i-1]) {
			return nil, fmt.Errorf("invalid NIBArchive table %d offset", i)
		}
	}
	for i := range tables {
		tables[i].data = data[starts[i]:starts[i+1]]
		minimum := [4]int{3, 1, 2, 2}[i]
		if counts[i] < 0 || counts[i] > len(tables[i].data)/minimum {
			return nil, fmt.Errorf("invalid NIBArchive table %d count", i)
		}
	}

	keys := make([]string, counts[1])
	for i := range keys {
		keys[i] = string(tables[1].take(tables[1].varint()))
	}
	classes := make([]string, counts[3])
	for i := range classes {
		length, extras := tables[3].varint(), tables[3].varint()
		if extras > len(tables[3].data)/4 {
			return nil, fmt.Errorf("invalid NIBArchive class extras")
		}
		tables[3].take(extras * 4)
		classes[i] = string(bytes.TrimSuffix(tables[3].take(length), []byte{0}))
	}
	values := make([]Value, counts[2])
	for i := range values {
		r := &tables[2]
		key, kind := r.varint(), Kind(r.little(1))
		if key >= len(keys) {
			return nil, fmt.Errorf("invalid NIBArchive value %d key", i)
		}
		v := Value{Key: keys[key], Kind: kind}
		switch kind {
		case Int8, Int16, Int32, Int64:
			v.bits = r.little(1 << kind)
		case Float, Reference:
			v.bits = r.little(4)
			if kind == Reference && v.bits >= uint64(counts[0]) {
				return nil, fmt.Errorf("invalid NIBArchive object reference")
			}
		case Double:
			v.bits = r.little(8)
		case Data:
			v.Data = r.take(r.varint())
		case True, False, Nil:
		default:
			return nil, fmt.Errorf("unsupported NIBArchive value type %d", kind)
		}
		values[i] = v
	}
	archive := &Archive{Objects: make([]Object, counts[0])}
	for i := range archive.Objects {
		r := &tables[0]
		class, first, count := r.varint(), r.varint(), r.varint()
		if class >= len(classes) || first > len(values) || count > len(values)-first {
			return nil, fmt.Errorf("invalid NIBArchive object %d range", i)
		}
		archive.Objects[i] = Object{Class: classes[class], Values: values[first : first+count]}
	}
	for i, r := range tables {
		if r.failed {
			return nil, fmt.Errorf("truncated NIBArchive table %d", i)
		}
	}
	if len(archive.Objects) == 0 {
		return nil, fmt.Errorf("empty NIBArchive")
	}
	return archive, nil
}
