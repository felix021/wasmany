package harmony

import (
	"bytes"
	"encoding/binary"
	"math"
	"math/big"
	"slices"
	"strconv"

	"github.com/felix021/wasmany/pkg/ios/arm64"
)

const (
	napiInvalidArg          = 1
	napiGenericFailure      = 9
	napiBigIntExpected      = 17
	napiArrayBufferExpected = 19
	maxNapiBigIntWords      = 4096
)

// For BigInt, s holds an immutable, little-endian unsigned magnitude in
// 64-bit words and i records its sign. The representation works identically
// on native Go and wasm regardless of the width of math/big.Word.
func newArkBigInt(data []byte, negative bool) pandaVal {
	var zero [8]byte
	for len(data) >= 8 && bytes.Equal(data[len(data)-8:], zero[:]) {
		data = data[:len(data)-8]
	}
	value := pandaVal{kind: pvBigInt, s: string(data)}
	if len(data) > 0 && negative {
		value.i = 1
	}
	return value
}

func newArkBigInt64(n uint64, signed bool) pandaVal {
	negative := signed && int64(n) < 0
	if negative {
		n = -n
	}
	var data [8]byte
	binary.LittleEndian.PutUint64(data[:], n)
	return newArkBigInt(data[:], negative)
}

func (v pandaVal) bigIntMagnitude() uint64 {
	if len(v.s) < 8 {
		return 0
	}
	return binary.LittleEndian.Uint64([]byte(v.s[:8]))
}

func (v pandaVal) bigIntLowWord() uint64 {
	word := v.bigIntMagnitude()
	if v.i != 0 {
		return -word
	}
	return word
}

func (v pandaVal) bigIntString() string {
	var text string
	if len(v.s) <= 8 {
		text = strconv.FormatUint(v.bigIntMagnitude(), 10)
	} else {
		data := []byte(v.s)
		slices.Reverse(data)
		text = new(big.Int).SetBytes(data).String()
	}
	if v.i != 0 {
		return "-" + text
	}
	return text
}

func (m *nativeModule) napiBigInt(name string, c *arm64.CPU, v pandaVal, valid bool) uint64 {
	x, memory := &c.X, c.Mem
	switch name {
	case "napi_create_bigint_int64", "napi_create_bigint_uint64":
		if !napiWritable(memory, x[2], 8) {
			return napiInvalidArg
		}
		value := newArkBigInt64(x[1], name == "napi_create_bigint_int64")
		memory.Write64(x[2], m.handle(value))
		return 0
	case "napi_create_bigint_words":
		if x[2] > maxNapiBigIntWords || x[3] == 0 || !napiWritable(memory, x[4], 8) {
			return napiInvalidArg
		}
		var data []byte
		if x[2] != 0 {
			var ok bool
			data, ok = memory.Slice(x[3], x[2]*8)
			if !ok {
				return napiInvalidArg
			}
		}
		m.work += uint64(len(data))
		memory.Write64(x[4], m.handle(newArkBigInt(data, uint32(x[1]) != 0)))
		return 0
	}
	if !valid {
		return napiInvalidArg
	}
	if v.kind != pvBigInt {
		return napiBigIntExpected
	}
	negative := v.i != 0
	if name == "napi_get_value_bigint_words" {
		if !napiWritable(memory, x[3], 8) || (x[2] == 0) != (x[4] == 0) {
			return napiInvalidArg
		}
		total := uint64(len(v.s) / 8)
		if x[4] != 0 {
			count := min(memory.Read64(x[3]), total)
			if !napiWritable(memory, x[2], 4) || (count > 0 && !napiWritable(memory, x[4], count*8)) {
				return napiInvalidArg
			}
			memory.Write32(x[2], uint32(v.i))
			if count > 0 {
				memory.WriteBytes(x[4], []byte(v.s[:count*8]))
				m.work += count * 8
			}
		}
		memory.Write64(x[3], total)
		return 0
	}
	if !napiWritable(memory, x[2], 8) || !napiWritable(memory, x[3], 1) {
		return napiInvalidArg
	}
	exact := len(v.s) <= 8
	if name == "napi_get_value_bigint_uint64" {
		exact = exact && !negative
	} else if negative {
		exact = exact && v.bigIntMagnitude() <= 1<<63
	} else {
		exact = exact && v.bigIntMagnitude() <= math.MaxInt64
	}
	memory.Write64(x[2], v.bigIntLowWord())
	memory.Write8(x[3], byte(pandaBool(exact).i))
	return 0
}
