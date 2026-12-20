package rt

import (
	_ "embed"
	"strings"
	"sync"
	"unicode/utf8"
)

//go:generate java charsetgen/GenerateGBTables.java charset_gb.bin

// OpenJDK 21's GBK mapping covers 126 rows of 190 double-byte codes.
// GB2312 uses a bitmap over its 94×94 region, with two different mappings
// for the middle dot and horizontal bar. A second bitmap records which
// invalid GB2312 pairs are unmappable rather than malformed.
//
//go:embed charset_gb.bin
var gbTables string

const (
	gbkTableBytes   = 126 * 190 * 2
	gb2312MaskBytes = (94*94 + 7) / 8
)

func gbkPair(a, b byte) rune {
	col := int(b) - 0x40
	if b > 0x7f {
		col--
	}
	index := (int(a)-0x81)*190 + col
	return rune(gbTables[2*index])<<8 | rune(gbTables[2*index+1])
}

func gbTableBit(offset, bit int) bool {
	return gbTables[offset+bit/8]&(1<<uint(bit%8)) != 0
}

func gb2312Pair(a, b byte) rune {
	if a < 0xa1 || a > 0xfe || b < 0xa1 || b > 0xfe {
		return 0
	}
	if !gbTableBit(gbkTableBytes, (int(a)-0xa1)*94+int(b)-0xa1) {
		return 0
	}
	switch uint16(a)<<8 | uint16(b) {
	case 0xa1a4:
		return 0x30fb
	case 0xa1aa:
		return 0x2015
	default:
		return gbkPair(a, b)
	}
}

func gbDecodeRune(data []byte, end, gb2312 bool) (rune, int, int) {
	a := data[0]
	if a < 0x80 {
		return rune(a), 1, nioUnderflow
	}
	if len(data) == 1 {
		if !end {
			return 0, 0, nioUnderflow
		}
		return 0, 1, nioMalformed
	}
	b := data[1]
	if gb2312 {
		if r := gb2312Pair(a, b); r != 0 {
			return r, 2, nioUnderflow
		}
		if b >= 0x80 && gbTableBit(gbkTableBytes+gb2312MaskBytes, (int(a)-0x80)*128+int(b)-0x80) {
			return 0, 2, nioUnmappable
		}
	} else if a >= 0x81 && a <= 0xfe {
		if b >= 0x40 && b <= 0xfe && b != 0x7f {
			return gbkPair(a, b), 2, nioUnderflow
		}
		if b == 0xff {
			return 0, 2, nioUnmappable
		}
	}
	return 0, 1, nioMalformed
}

// decodeGBString implements replacement decoding for String and the
// Charset convenience method, sharing byte classification with NIO.
func decodeGBString(b []byte, gb2312 bool) string {
	for i, c := range b {
		if c < 0x80 {
			continue
		}
		var out strings.Builder
		out.Grow(len(b) + (len(b)-i)/2)
		out.Write(b[:i])
		for rest := b[i:]; len(rest) != 0; {
			r, n, kind := gbDecodeRune(rest, true, gb2312)
			if kind != nioUnderflow {
				r = utf8.RuneError
			}
			out.WriteRune(r)
			rest = rest[n:]
		}
		return out.String()
	}
	return string(b)
}

// Build the reverse map only when a caller encodes non-ASCII text. Every
// assigned double-byte code maps to a unique character in each charset,
// verified by the generator against the JDK encoder.
var gbkEncode = sync.OnceValue(func() *[1 << 16]uint16 {
	table := new([1 << 16]uint16)
	for a := 0x81; a <= 0xfe; a++ {
		for b := 0x40; b <= 0xfe; b++ {
			if b != 0x7f {
				table[gbkPair(byte(a), byte(b))] = uint16(a<<8 | b)
			}
		}
	}
	return table
})

var gb2312Encode = sync.OnceValue(func() *[1 << 16]uint16 {
	table := new([1 << 16]uint16)
	for a := 0xa1; a <= 0xfe; a++ {
		for b := 0xa1; b <= 0xfe; b++ {
			if r := gb2312Pair(byte(a), byte(b)); r != 0 {
				table[r] = uint16(a<<8 | b)
			}
		}
	}
	return table
})

func gbEncodeRune(dst []byte, r rune, gb2312 bool) int {
	switch {
	case r < 0x80:
		dst[0] = byte(r)
		return 1
	case r > 0xffff:
		return 0
	}
	var pair uint16
	if gb2312 {
		pair = gb2312Encode()[r]
	} else {
		pair = gbkEncode()[r]
	}
	if pair == 0 {
		return 0
	}
	dst[0], dst[1] = byte(pair>>8), byte(pair)
	return 2
}
